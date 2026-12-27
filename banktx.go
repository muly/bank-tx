// Package banktx parses bank and credit card statements and CSV exports into
// one normalized transaction format.
//
// It builds on the format-specific packages bofa_cc, bofa_chk and td, and is
// meant to be imported by other programs (for example github.com/muly/exp-api).
// The package uses only the Go standard library.
//
// Supported sources:
//
//	SourceBofACCText  Bank of America credit card statement (plain text)
//	SourceBofAChkText Bank of America checking statement (plain text)
//	SourceBofASavText Bank of America savings statement (plain text)
//	SourceTDText      TD Bank checking statement (plain text)
//	SourceSynchronyCCText Synchrony credit card statement (plain text)
//	SourceBofAChkCSV  Bank of America checking CSV export
//	SourceBofACCCSV   Bank of America credit card CSV export
//
// Amount sign convention: Amount is signed from the account's point of view.
// Positive amounts increase the account balance (deposits to checking,
// payments/credits on a credit card); negative amounts decrease it
// (withdrawals, checks, fees, card purchases).
package banktx

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/muly/bank-tx/bofa_cc"
	"github.com/muly/bank-tx/bofa_chk"
	"github.com/muly/bank-tx/synchrony_cc"
	"github.com/muly/bank-tx/td"
	"github.com/muly/bank-tx/util"
)

// Source identifies the statement or export format to parse.
type Source string

// Supported sources.
const (
	SourceBofACCText  Source = "bofa_cc"
	SourceBofAChkText Source = "bofa_chk"
	SourceBofASavText Source = "bofa_sav"
	SourceTDText          Source = "td"
	SourceSynchronyCCText Source = "synchrony_cc"
	SourceBofAChkCSV Source = "bofa_chk_csv"
	SourceBofACCCSV  Source = "bofa_cc_csv"
)

// ErrUnknownSource is returned by Parse when the source is not supported.
var ErrUnknownSource = errors.New("banktx: unknown source")

// Sources returns the list of supported sources.
func Sources() []Source {
	return []Source{SourceBofACCText, SourceBofAChkText, SourceBofASavText, SourceTDText, SourceSynchronyCCText, SourceBofAChkCSV, SourceBofACCCSV}
}

// Valid reports whether s is a supported source.
func (s Source) Valid() bool {
	for _, k := range Sources() {
		if s == k {
			return true
		}
	}
	return false
}

// Transaction is a normalized transaction from any supported source.
type Transaction struct {
	// Source is the format the transaction was parsed from.
	Source Source `json:"source"`
	// Account is the statement account or card number when the source
	// provides one (CSV exports usually do not), always masked to its last 4
	// digits as "XXXX-1234". Full account or card numbers are never stored.
	Account string `json:"account,omitempty"`
	// TransactionDate is the date the transaction happened. Zero when the
	// source only provides a posting date.
	TransactionDate time.Time `json:"transaction_date"`
	// PostingDate is the date the transaction posted.
	PostingDate time.Time `json:"posting_date"`
	Description string    `json:"description"`
	// ReferenceNumber is the bank reference number when available.
	ReferenceNumber string `json:"reference_number,omitempty"`
	// Address is the merchant address from BofA credit card CSV exports.
	Address string `json:"address,omitempty"`
	// Amount is signed: positive increases the account balance, negative
	// decreases it. See the package comment.
	Amount float64 `json:"amount"`
	// RunningBalance is the balance after the transaction, when the source
	// provides it (BofA checking CSV).
	RunningBalance *float64 `json:"running_balance,omitempty"`
	// Section is the statement section or category, e.g.
	// "Purchases and Adjustments" or "Electronic Deposits".
	Section string `json:"section,omitempty"`
	// StatementPeriod is "YYYY-MM-DD/YYYY-MM-DD" when the source has a
	// statement period.
	StatementPeriod string `json:"statement_period,omitempty"`
}

// Statement is a normalized statement or CSV export.
type Statement struct {
	Source          Source    `json:"source"`
	Account         string    `json:"account,omitempty"`
	PeriodStartDate time.Time `json:"period_start_date"`
	PeriodEndDate   time.Time `json:"period_end_date"`
	// BeginningBalance and EndingBalance are set when the source provides
	// them. HasBeginningBalance / HasEndingBalance say whether they are known.
	BeginningBalance    float64 `json:"beginning_balance"`
	EndingBalance       float64 `json:"ending_balance"`
	HasBeginningBalance bool    `json:"has_beginning_balance"`
	HasEndingBalance    bool    `json:"has_ending_balance"`

	Transactions []Transaction `json:"transactions"`
}

// Parse reads a statement or export of the given source and returns it in the
// normalized format.
func Parse(source Source, r io.Reader) (*Statement, error) {
	switch source {
	case SourceBofACCText:
		return ParseBofACCText(r)
	case SourceBofAChkText:
		return ParseBofAChkText(r)
	case SourceBofASavText:
		return ParseBofASavText(r)
	case SourceTDText:
		return ParseTDText(r)
	case SourceSynchronyCCText:
		return ParseSynchronyCCText(r)
	case SourceBofAChkCSV:
		return ParseBofAChkCSV(r)
	case SourceBofACCCSV:
		return ParseBofACCCSV(r)
	}
	return nil, fmt.Errorf("%w: %q (supported: %s)", ErrUnknownSource, source, joinSources())
}

func joinSources() string {
	s := Sources()
	parts := make([]string, len(s))
	for i, v := range s {
		parts[i] = string(v)
	}
	return strings.Join(parts, ", ")
}

func periodString(start, end time.Time) string {
	if start.IsZero() || end.IsZero() {
		return ""
	}
	return start.Format("2006-01-02") + "/" + end.Format("2006-01-02")
}

func floatPtr(v float64) *float64 { return &v }

// ParseBofACCText parses Bank of America credit card statement text.
func ParseBofACCText(r io.Reader) (*Statement, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	s, err := bofa_cc.ParseStatement(string(data))
	if err != nil {
		return nil, err
	}
	period := periodString(s.PeriodStartDate, s.PeriodEndDate)
	out := &Statement{
		Source:              SourceBofACCText,
		Account:             util.MaskAccount(s.AccountNumber),
		PeriodStartDate:     s.PeriodStartDate,
		PeriodEndDate:       s.PeriodEndDate,
		BeginningBalance:    s.BeginningBalance,
		EndingBalance:       s.EndingBalance,
		HasBeginningBalance: true,
		HasEndingBalance:    true,
	}
	for _, t := range s.Transactions {
		out.Transactions = append(out.Transactions, Transaction{
			Source:          SourceBofACCText,
			Account:         util.MaskAccount(s.AccountNumber),
			TransactionDate: t.TransactionDate,
			PostingDate:     t.PostingDate,
			Description:     t.Description,
			ReferenceNumber: t.ReferenceNumber,
			// Statement text: purchases positive, payments negative.
			Amount:          -t.Amount,
			Section:         t.Category,
			StatementPeriod: period,
		})
	}
	return out, nil
}

// ParseTDText parses TD Bank checking statement text.
func ParseTDText(r io.Reader) (*Statement, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	s, err := td.ParseStatement(string(data))
	if err != nil {
		return nil, err
	}
	period := periodString(s.PeriodStartDate, s.PeriodEndDate)
	out := &Statement{
		Source:              SourceTDText,
		Account:             util.MaskAccount(s.AccountNumber),
		PeriodStartDate:     s.PeriodStartDate,
		PeriodEndDate:       s.PeriodEndDate,
		BeginningBalance:    s.BeginningBalance,
		EndingBalance:       s.EndingBalance,
		HasBeginningBalance: true,
		HasEndingBalance:    true,
	}
	for _, t := range s.Transactions {
		amount := t.Amount
		if !t.IsCredit() && amount > 0 {
			amount = -amount
		}
		out.Transactions = append(out.Transactions, Transaction{
			Source:          SourceTDText,
			Account:         util.MaskAccount(s.AccountNumber),
			PostingDate:     t.PostingDate,
			Description:     t.Description,
			Amount:          amount,
			Section:         t.Category,
			StatementPeriod: period,
		})
	}
	return out, nil
}

// ParseBofAChkText parses Bank of America checking monthly statement text.
func ParseBofAChkText(r io.Reader) (*Statement, error) {
	return parseBofADepositText(SourceBofAChkText, r)
}

// ParseBofASavText parses Bank of America savings monthly statement text.
func ParseBofASavText(r io.Reader) (*Statement, error) {
	return parseBofADepositText(SourceBofASavText, r)
}

func parseBofADepositText(source Source, r io.Reader) (*Statement, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	s, err := bofa_chk.ParseDepositStatement(string(source), string(data))
	if err != nil {
		return nil, err
	}
	period := periodString(s.PeriodStartDate, s.PeriodEndDate)
	out := &Statement{
		Source:              source,
		Account:             util.MaskAccount(s.AccountNumber),
		PeriodStartDate:     s.PeriodStartDate,
		PeriodEndDate:       s.PeriodEndDate,
		BeginningBalance:    s.BeginningBalance,
		EndingBalance:       s.EndingBalance,
		HasBeginningBalance: s.HasBeginningBalance,
		HasEndingBalance:    s.HasEndingBalance,
	}
	for _, t := range s.Transactions {
		out.Transactions = append(out.Transactions, Transaction{
			Source:          source,
			Account:         util.MaskAccount(s.AccountNumber),
			PostingDate:     t.PostingDate,
			Description:     t.Description,
			Amount:          t.Amount,
			Section:         t.Category,
			StatementPeriod: period,
		})
	}
	return out, nil
}

// ParseBofAChkCSV parses a Bank of America checking CSV export. The
// "Beginning balance as of ..." row is used for BeginningBalance and is not
// returned as a transaction.
func ParseBofAChkCSV(r io.Reader) (*Statement, error) {
	s, err := bofa_chk.Parse(r)
	if err != nil {
		return nil, err
	}
	out := &Statement{
		Source:              SourceBofAChkCSV,
		BeginningBalance:    s.BeginningBalance,
		EndingBalance:       s.EndingBalance,
		HasBeginningBalance: s.HasBeginningBalance,
		HasEndingBalance:    s.HasEndingBalance,
	}
	for _, t := range s.Transactions {
		if t.IsBalanceRow() || !t.HasAmount {
			continue
		}
		tx := Transaction{
			Source:          SourceBofAChkCSV,
			TransactionDate: t.Date,
			PostingDate:     t.Date,
			Description:     t.Description,
			Amount:          t.Amount,
		}
		if t.HasRunningBalance {
			tx.RunningBalance = floatPtr(t.RunningBalance)
		}
		out.Transactions = append(out.Transactions, tx)
	}
	if n := len(out.Transactions); n > 0 {
		out.PeriodStartDate = out.Transactions[0].PostingDate
		out.PeriodEndDate = out.Transactions[n-1].PostingDate
		for _, t := range out.Transactions {
			if t.PostingDate.Before(out.PeriodStartDate) {
				out.PeriodStartDate = t.PostingDate
			}
			if t.PostingDate.After(out.PeriodEndDate) {
				out.PeriodEndDate = t.PostingDate
			}
		}
		p := periodString(out.PeriodStartDate, out.PeriodEndDate)
		for i := range out.Transactions {
			out.Transactions[i].StatementPeriod = p
		}
	}
	return out, nil
}

// ParseBofACCCSV parses a Bank of America credit card CSV export.
func ParseBofACCCSV(r io.Reader) (*Statement, error) {
	txs, err := bofa_cc.ParseCSV(r)
	if err != nil {
		return nil, err
	}
	out := &Statement{Source: SourceBofACCCSV}
	for _, t := range txs {
		out.Transactions = append(out.Transactions, Transaction{
			Source:          SourceBofACCCSV,
			PostingDate:     t.PostedDate,
			Description:     t.Payee,
			ReferenceNumber: t.ReferenceNumber,
			Address:         t.Address,
			// CSV export sign already matches the convention:
			// purchases negative, payments positive.
			Amount: t.Amount,
		})
	}
	if n := len(out.Transactions); n > 0 {
		out.PeriodStartDate = out.Transactions[0].PostingDate
		out.PeriodEndDate = out.Transactions[0].PostingDate
		for _, t := range out.Transactions {
			if t.PostingDate.Before(out.PeriodStartDate) {
				out.PeriodStartDate = t.PostingDate
			}
			if t.PostingDate.After(out.PeriodEndDate) {
				out.PeriodEndDate = t.PostingDate
			}
		}
	}
	return out, nil
}

// ParseSynchronyCCText parses Synchrony Bank credit card statement text.
func ParseSynchronyCCText(r io.Reader) (*Statement, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	s, err := synchrony_cc.ParseStatement(string(data))
	if err != nil {
		return nil, err
	}
	period := periodString(s.PeriodStartDate, s.PeriodEndDate)
	out := &Statement{
		Source:              SourceSynchronyCCText,
		Account:             util.MaskAccount(s.AccountNumber),
		PeriodStartDate:     s.PeriodStartDate,
		PeriodEndDate:       s.PeriodEndDate,
		BeginningBalance:    s.BeginningBalance,
		EndingBalance:       s.EndingBalance,
		HasBeginningBalance: true,
		HasEndingBalance:    true,
	}
	for _, t := range s.Transactions {
		amt := -t.Amount
		if amt == 0 {
			amt = 0
		}
		out.Transactions = append(out.Transactions, Transaction{
			Source:          SourceSynchronyCCText,
			Account:         util.MaskAccount(s.AccountNumber),
			PostingDate:     t.Date,
			Description:     t.Description,
			ReferenceNumber: t.ReferenceNumber,
			// Statement text: purchases/fees/interest positive, payments/credits negative.
			Amount:          amt,
			Section:         t.Category,
			StatementPeriod: period,
		})
	}
	return out, nil
}

// Package bofa_chk parses Bank of America checking account CSV exports
// (columns Date, Description, Amount, Running Bal.).
//
// It is ported from the BofA checking CSV importer in github.com/muly/exp-api
// (api/tx/bofa-chk.go) and reimplemented on the standard library so that
// bank-tx stays dependency-free.
package bofa_chk

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/muly/bank-tx/internal/csvutil"
)

// DateFormat is the date layout used in BofA checking CSV exports (e.g. 02/15/2018).
const DateFormat = "01/02/2006"

// Transaction is one row of a BofA checking CSV export.
type Transaction struct {
	Date           time.Time
	Description    string
	Amount         float64
	RunningBalance float64
	// HasAmount is false for the "Beginning balance as of ..." row, whose
	// Amount column is empty.
	HasAmount bool
	// HasRunningBalance is false when the Running Bal. column is empty.
	HasRunningBalance bool
}

// IsBalanceRow reports whether the row is the "Beginning balance as of ..."
// summary row that BofA puts at the top of the export rather than a real
// transaction.
func (t Transaction) IsBalanceRow() bool {
	return !t.HasAmount && strings.HasPrefix(strings.ToLower(t.Description), "beginning balance")
}

// Statement is the parsed content of a BofA checking CSV export.
type Statement struct {
	Transactions []Transaction
	// BeginningBalance and EndingBalance come from the Running Bal. column
	// when it is present.
	BeginningBalance    float64
	EndingBalance       float64
	HasBeginningBalance bool
	HasEndingBalance    bool
}

// Parse reads a BofA checking CSV export. Summary lines that BofA writes
// before the "Date,Description,Amount,Running Bal." header are skipped.
func Parse(r io.Reader) (*Statement, error) {
	records, err := csvutil.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("bofa_chk: %w", err)
	}

	headerIdx := -1
	var col map[string]int
	for i, rec := range records {
		c := columns(rec.Fields)
		if _, ok := c["date"]; !ok {
			continue
		}
		if _, ok := c["description"]; !ok {
			continue
		}
		if _, ok := c["amount"]; !ok {
			continue
		}
		headerIdx, col = i, c
		break
	}
	if headerIdx < 0 {
		return nil, fmt.Errorf("bofa_chk: header row \"Date,Description,Amount,Running Bal.\" not found")
	}

	stmt := &Statement{}
	for _, rec := range records[headerIdx+1:] {
		if isBlank(rec.Fields) {
			continue
		}
		dateStr := field(rec.Fields, col["date"])
		if dateStr == "" {
			continue // trailing summary rows without a date
		}
		date, err := time.Parse(DateFormat, dateStr)
		if err != nil {
			return nil, fmt.Errorf("bofa_chk: line %d: invalid date %q", rec.Line, dateStr)
		}
		tx := Transaction{Date: date, Description: field(rec.Fields, col["description"])}

		amount, ok, err := csvutil.ParseAmount(field(rec.Fields, col["amount"]))
		if err != nil {
			return nil, fmt.Errorf("bofa_chk: line %d: %w", rec.Line, err)
		}
		tx.Amount, tx.HasAmount = amount, ok

		if idx, has := col["runningbal"]; has {
			bal, ok, err := csvutil.ParseAmount(field(rec.Fields, idx))
			if err != nil {
				return nil, fmt.Errorf("bofa_chk: line %d: running balance: %w", rec.Line, err)
			}
			tx.RunningBalance, tx.HasRunningBalance = bal, ok
		}
		stmt.Transactions = append(stmt.Transactions, tx)
	}

	stmt.setBalances()
	return stmt, nil
}

func (s *Statement) setBalances() {
	txs := s.Transactions
	if len(txs) == 0 {
		return
	}
	first := txs[0]
	switch {
	case first.IsBalanceRow() && first.HasRunningBalance:
		s.BeginningBalance, s.HasBeginningBalance = first.RunningBalance, true
	case first.HasRunningBalance && first.HasAmount:
		s.BeginningBalance, s.HasBeginningBalance = first.RunningBalance-first.Amount, true
	}
	for i := len(txs) - 1; i >= 0; i-- {
		if txs[i].HasRunningBalance {
			s.EndingBalance, s.HasEndingBalance = txs[i].RunningBalance, true
			break
		}
	}
}

func columns(fields []string) map[string]int {
	c := make(map[string]int, len(fields))
	for i, f := range fields {
		c[csvutil.NormalizeHeader(f)] = i
	}
	return c
}

func field(fields []string, idx int) string {
	if idx < 0 || idx >= len(fields) {
		return ""
	}
	return strings.TrimSpace(fields[idx])
}

func isBlank(fields []string) bool {
	for _, f := range fields {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

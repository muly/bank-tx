package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	banktx "github.com/muly/bank-tx"
)

// TableName is the muly/api store table (Firestore collection) for transactions.
const TableName = "tx"

// dateLayout is the layout used for the *_day fields stored alongside dates.
const dateLayout = "2006-01-02"

// TxRecord is a stored bank transaction: a banktx.Transaction plus a
// deterministic ID used for deduplication. It implements
// github.com/muly/api/api.Resource, so muly/api's generic CRUD and UI
// handlers can serve it.
//
// Dates are stored as "YYYY-MM-DD" strings (not time.Time): muly/api's UI
// handlers decode stored records with mapstructure, which cannot decode the
// RFC 3339 strings that time.Time is stored as. Strings also make
// ?posting_date=YYYY-MM-DD equality filters work.
type TxRecord struct {
	ID string `json:"id" mapstructure:"id"`

	Source  banktx.Source `json:"source" mapstructure:"source"`
	Account string        `json:"account,omitempty" mapstructure:"account"`

	// TransactionDate and PostingDate are "YYYY-MM-DD", or "" when the
	// source does not provide the date.
	TransactionDate string `json:"transaction_date" mapstructure:"transaction_date"`
	PostingDate     string `json:"posting_date" mapstructure:"posting_date"`

	Description     string `json:"description" mapstructure:"description"`
	ReferenceNumber string `json:"reference_number,omitempty" mapstructure:"reference_number"`
	Address         string `json:"address,omitempty" mapstructure:"address"`

	Amount         float64  `json:"amount" mapstructure:"amount"`
	RunningBalance *float64 `json:"running_balance,omitempty" mapstructure:"running_balance"`

	Section         string `json:"section,omitempty" mapstructure:"section"`
	StatementPeriod string `json:"statement_period,omitempty" mapstructure:"statement_period"`

	// Occurrence is the 0-based index of this transaction among identical
	// transactions (same source, account, dates, description, reference and
	// amount) in the same upload. It lets genuinely repeated identical
	// transactions be stored separately while re-uploading the same
	// statement still produces the same IDs.
	Occurrence int `json:"occurrence" mapstructure:"occurrence"`
}

// NewTxRecord converts a parsed banktx.Transaction into a TxRecord with its
// deterministic ID (see DedupeKey).
func NewTxRecord(t banktx.Transaction, occurrence int) TxRecord {
	r := TxRecord{
		Source:          t.Source,
		Account:         t.Account,
		TransactionDate: dayString(t.TransactionDate),
		PostingDate:     dayString(t.PostingDate),
		Description:     t.Description,
		ReferenceNumber: t.ReferenceNumber,
		Address:         t.Address,
		Amount:          t.Amount,
		RunningBalance:  t.RunningBalance,
		Section:         t.Section,
		StatementPeriod: t.StatementPeriod,
		Occurrence:      occurrence,
	}
	r.ID = DedupeKey(r)
	return r
}

// Transaction returns the record as a banktx.Transaction.
func (r TxRecord) Transaction() banktx.Transaction {
	return banktx.Transaction{
		Source:          r.Source,
		Account:         r.Account,
		TransactionDate: parseDay(r.TransactionDate),
		PostingDate:     parseDay(r.PostingDate),
		Description:     r.Description,
		ReferenceNumber: r.ReferenceNumber,
		Address:         r.Address,
		Amount:          r.Amount,
		RunningBalance:  r.RunningBalance,
		Section:         r.Section,
		StatementPeriod: r.StatementPeriod,
	}
}

// DedupeKey returns the deterministic ID for r: "tx_" followed by the first
// 32 hex characters of the SHA-256 of its identifying fields and Occurrence.
func DedupeKey(r TxRecord) string {
	parts := []string{
		string(r.Source),
		r.Account,
		r.TransactionDate,
		r.PostingDate,
		strings.Join(strings.Fields(r.Description), " "),
		r.ReferenceNumber,
		strconv.FormatFloat(math.Round(r.Amount*100)/100, 'f', 2, 64),
		strconv.Itoa(r.Occurrence),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return "tx_" + hex.EncodeToString(sum[:16])
}

// occurrenceKey identifies transactions that are indistinguishable apart
// from their position in the statement.
func occurrenceKey(r TxRecord) string {
	c := r
	c.Occurrence = 0
	return DedupeKey(c)
}

func dayString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(dateLayout)
}

// ---- api.Resource -------------------------------------------------------

// TableName returns the store table for transactions.
func (r *TxRecord) TableName() string { return TableName }

// SetID sets the record ID (called by muly/api on POST).
func (r *TxRecord) SetID(id string) { r.ID = id }

// PreProcess validates a record created through POST /api/tx and fills in
// derived fields. When no ID was supplied in the "ID" header, the
// deterministic dedupe key is used instead of the random UUID muly/api
// assigns.
func (r *TxRecord) PreProcess(ctx context.Context) error {
	if r.Source != "" && !r.Source.Valid() {
		return fmt.Errorf("unknown source %q", r.Source)
	}
	if strings.TrimSpace(r.Description) == "" {
		return fmt.Errorf("description is required")
	}
	if err := normalizeDates(r); err != nil {
		return err
	}
	if r.ID == "" || isUUID(r.ID) {
		r.ID = DedupeKey(*r)
	}
	return nil
}

// PostProcess is a no-op.
func (r *TxRecord) PostProcess(ctx context.Context) error { return nil }

// ValidateQueryParam accepts any list query parameters (they are applied as
// equality filters by muly/api).
func (r *TxRecord) ValidateQueryParam(q url.Values) bool { return true }

// Filter includes every record in list views.
func (r *TxRecord) Filter() bool { return true }

// PrepareForView is a no-op.
func (r *TxRecord) PrepareForView(ctx context.Context) error { return nil }

// ValidatePatch checks date and source fields in a PATCH body.
func (r *TxRecord) ValidatePatch(ctx context.Context, fields map[string]interface{}) error {
	for _, k := range []string{"transaction_date", "posting_date"} {
		v, ok := fields[k]
		if !ok {
			continue
		}
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s must be a YYYY-MM-DD string", k)
		}
		if _, err := normalizeDay(s); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	if v, ok := fields["source"]; ok {
		if s, ok := v.(string); !ok || (s != "" && !banktx.Source(s).Valid()) {
			return fmt.Errorf("unknown source")
		}
	}
	return nil
}

// normalizeDates accepts "", "YYYY-MM-DD" or RFC 3339 for the date fields
// and stores them as "YYYY-MM-DD".
func normalizeDates(r *TxRecord) error {
	for _, p := range []*string{&r.TransactionDate, &r.PostingDate} {
		n, err := normalizeDay(*p)
		if err != nil {
			return err
		}
		*p = n
	}
	return nil
}

func normalizeDay(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if t, err := time.Parse(dateLayout, s); err == nil {
		return t.Format(dateLayout), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return dayString(t), nil
	}
	return "", fmt.Errorf("invalid date %q (want YYYY-MM-DD)", s)
}

func parseDay(s string) time.Time {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// isUUID reports whether s looks like the random UUID muly/api assigns when
// a POST has no ID header (8-4-4-4-12 hex).
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// RunningBalanceText formats RunningBalance for display ("" when unknown).
func (r TxRecord) RunningBalanceText() string {
	if r.RunningBalance == nil {
		return ""
	}
	return strconv.FormatFloat(*r.RunningBalance, 'f', 2, 64)
}

package bofa_cc

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/muly/bank-tx/internal/csvutil"
)

// CSVDateFormat is the posted-date layout in BofA credit card CSV exports (e.g. 02/21/2018).
const CSVDateFormat = "01/02/2006"

// CSVTransaction is one row of a BofA credit card CSV export
// (columns Posted Date, Reference Number, Payee, Address, Amount).
//
// Amount keeps the sign used by the export: purchases and fees are negative,
// payments and credits are positive.
type CSVTransaction struct {
	PostedDate      time.Time
	ReferenceNumber string
	Payee           string
	Address         string
	Amount          float64
}

// ParseCSV reads a BofA credit card CSV export. This completes the
// "//TODO: transfer method" left unfinished in github.com/muly/exp-api
// (api/tx/bofa-cc.go). Header matching ignores case, spaces and underscores,
// so both "Posted Date" and "PostedDate" are accepted.
func ParseCSV(r io.Reader) ([]CSVTransaction, error) {
	records, err := csvutil.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("bofa_cc csv: %w", err)
	}

	headerIdx := -1
	var col map[string]int
	for i, rec := range records {
		c := map[string]int{}
		for j, f := range rec.Fields {
			c[csvutil.NormalizeHeader(f)] = j
		}
		_, hasDate := c["posteddate"]
		_, hasPayee := c["payee"]
		_, hasAmount := c["amount"]
		if hasDate && hasPayee && hasAmount {
			headerIdx, col = i, c
			break
		}
	}
	if headerIdx < 0 {
		return nil, fmt.Errorf("bofa_cc csv: header row \"Posted Date,Reference Number,Payee,Address,Amount\" not found")
	}

	get := func(fields []string, name string) string {
		idx, ok := col[name]
		if !ok || idx >= len(fields) {
			return ""
		}
		return strings.TrimSpace(fields[idx])
	}

	var txs []CSVTransaction
	for _, rec := range records[headerIdx+1:] {
		blank := true
		for _, f := range rec.Fields {
			if strings.TrimSpace(f) != "" {
				blank = false
				break
			}
		}
		if blank {
			continue
		}
		dateStr := get(rec.Fields, "posteddate")
		if dateStr == "" {
			continue
		}
		posted, err := time.Parse(CSVDateFormat, dateStr)
		if err != nil {
			return nil, fmt.Errorf("bofa_cc csv: line %d: invalid posted date %q", rec.Line, dateStr)
		}
		amount, ok, err := csvutil.ParseAmount(get(rec.Fields, "amount"))
		if err != nil {
			return nil, fmt.Errorf("bofa_cc csv: line %d: %w", rec.Line, err)
		}
		if !ok {
			return nil, fmt.Errorf("bofa_cc csv: line %d: missing amount", rec.Line)
		}
		txs = append(txs, CSVTransaction{
			PostedDate:      posted,
			ReferenceNumber: get(rec.Fields, "referencenumber"),
			Payee:           get(rec.Fields, "payee"),
			Address:         get(rec.Fields, "address"),
			Amount:          amount,
		})
	}
	return txs, nil
}

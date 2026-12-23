# bank-tx

A dependency-free Go library that parses bank and credit card statements and
CSV exports into transactions. It is designed to be imported by other programs
(for example `github.com/muly/exp-api`); a small command-line tool lives in
`cmd/bank-tx`.

```
go get github.com/muly/bank-tx
```

## Packages

| Package | Input | Entry point |
| --- | --- | --- |
| `github.com/muly/bank-tx` | any supported source | `banktx.Parse(source, r)` → normalized `*banktx.Statement` |
| `github.com/muly/bank-tx/bofa_cc` | BofA credit card statement text | `bofa_cc.ParseStatement(string)` |
| `github.com/muly/bank-tx/bofa_cc` | BofA credit card CSV export | `bofa_cc.ParseCSV(io.Reader)` |
| `github.com/muly/bank-tx/bofa_chk` | BofA checking CSV export | `bofa_chk.Parse(io.Reader)` |
| `github.com/muly/bank-tx/td` | TD Bank checking statement text | `td.ParseStatement(string)` |

## Supported sources

| Source constant | Value | Format |
| --- | --- | --- |
| `banktx.SourceBofACCText` | `bofa_cc` | Bank of America credit card statement, plain text (copied/extracted from the PDF) |
| `banktx.SourceTDText` | `td` | TD Bank checking statement, plain text |
| `banktx.SourceBofAChkCSV` | `bofa_chk_csv` | Bank of America checking CSV download (`Date,Description,Amount,Running Bal.`) |
| `banktx.SourceBofACCCSV` | `bofa_cc_csv` | Bank of America credit card CSV download (`Posted Date,Reference Number,Payee,Address,Amount`) |

PDF files are not read directly yet; extract their text first (for example with
`pdftotext -layout`).

## Library usage

```go
package main

import (
	"fmt"
	"os"

	banktx "github.com/muly/bank-tx"
)

func main() {
	f, err := os.Open("stmt.csv")
	if err != nil {
		panic(err)
	}
	defer f.Close()

	stmt, err := banktx.Parse(banktx.SourceBofAChkCSV, f)
	if err != nil {
		panic(err)
	}
	for _, tx := range stmt.Transactions {
		fmt.Println(tx.PostingDate.Format("2006-01-02"), tx.Description, tx.Amount)
	}
}
```

The normalized types:

```go
type Transaction struct {
	Source          Source
	Account         string
	TransactionDate time.Time // zero when the source only has a posting date
	PostingDate     time.Time
	Description     string
	ReferenceNumber string
	Address         string    // BofA credit card CSV
	Amount          float64   // signed, see below
	RunningBalance  *float64  // BofA checking CSV
	Section         string    // statement section, e.g. "Electronic Deposits"
	StatementPeriod string    // "YYYY-MM-DD/YYYY-MM-DD" when known
}

type Statement struct {
	Source              Source
	Account             string
	PeriodStartDate     time.Time
	PeriodEndDate       time.Time
	BeginningBalance    float64
	EndingBalance       float64
	HasBeginningBalance bool
	HasEndingBalance    bool
	Transactions        []Transaction
}

func Parse(source Source, r io.Reader) (*Statement, error)
func ParseBofACCText(r io.Reader) (*Statement, error)
func ParseTDText(r io.Reader) (*Statement, error)
func ParseBofAChkCSV(r io.Reader) (*Statement, error)
func ParseBofACCCSV(r io.Reader) (*Statement, error)
func Sources() []Source
```

**Amount sign convention.** In the normalized `banktx.Transaction`, `Amount`
is signed from the account's point of view: positive amounts increase the
balance (checking deposits; credit card payments and credits) and negative
amounts decrease it (withdrawals, checks, fees, card purchases). The
format-specific packages keep each source's own signs: BofA credit card
statement text prints purchases as positive and payments as negative, TD
statement text prints every amount as positive (use the section or
`td.Transaction.IsCredit()`), and both CSV exports already use the normalized
sign.

Notes on the CSV parsers (ported from `github.com/muly/exp-api`):

- BofA checking downloads may start with summary lines before the
  `Date,Description,Amount,Running Bal.` table; those are skipped. The
  `Beginning balance as of ...` row sets `BeginningBalance` and is not
  returned as a transaction. Quoted fields, thousands separators and a UTF-8
  BOM are handled.
- BofA credit card CSV headers are matched ignoring case, spaces and
  underscores.

## Command line

```
go install github.com/muly/bank-tx/cmd/bank-tx@latest

bank-tx -source bofa_cc statement.txt
bank-tx -source td statement.txt
bank-tx -source bofa_chk_csv stmt.csv [more.csv ...]
bank-tx -source bofa_cc_csv -format json export.csv
cat stmt.csv | bank-tx -source bofa_chk_csv
```

Output is normalized CSV on stdout by default, or JSON with `-format json`.
Errors go to stderr and the exit status is non-zero.

## Tests

```
go vet ./...
go test ./... -v
```

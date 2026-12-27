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
| `github.com/muly/bank-tx/synchrony_cc` | Synchrony credit card statement text | `synchrony_cc.ParseStatement(string)` |

## Supported sources

| Source constant | Value | Format |
| --- | --- | --- |
| `banktx.SourceBofACCText` | `bofa_cc` | Bank of America credit card statement, plain text (copied/extracted from the PDF) |
| `banktx.SourceTDText` | `td` | TD Bank checking statement, plain text |
| `banktx.SourceBofAChkText` | `bofa_chk` | Bank of America checking statement (plain text / layout-extracted PDF) |
| `banktx.SourceBofASavText` | `bofa_sav` | Bank of America savings statement (plain text / layout-extracted PDF) |
| `banktx.SourceSynchronyCCText` | `synchrony_cc` | Synchrony credit card statement (plain text / layout-extracted PDF) |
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


## Standalone API server and web UI

```
bank-tx/
  banktx.go, bofa_cc/, bofa_chk/, td/   parser library (standard library only)
  cmd/bank-tx/                         command-line tool
  api/                                 pure JSON HTTP API  (package api, github.com/muly/bank-tx/api)
  ui/                                  HTML UI: Go templates + HTMX (package ui, github.com/muly/bank-tx/ui)
    templates/                         layout, list, table (partial), detail, upload, upload_result (partial)
  cmd/bank-tx-api/                     standalone server mounting api + ui
  app.yaml, Dockerfile                 App Engine Standard / Cloud Run deployment
```

`cmd/bank-tx-api` runs bank-tx as its own HTTP API and web UI, built on
[`github.com/muly/api` v0.2.4](https://github.com/muly/api). The HTTP layer is split into two
packages with a strict separation:

| Package | Import path | Serves | Routes registered by `AddHandlers` |
| --- | --- | --- | --- |
| `api` | `github.com/muly/bank-tx/api` | pure JSON only; no templates, no UI routes | `/api/tx`, `/api/tx/`, `/api/tx/{id}`, `/api/tx/upload`, `/api/sources` |
| `ui` | `github.com/muly/bank-tx/ui` | HTML only: Go `html/template` pages + HTMX | `/tx`, `/tx/`, `/tx/{id}`, `/tx/{id}/delete`, `/tx/upload` |

`ui` imports `api` for the stored-record model (`api.TxRecord`) and the statement
import logic (`api.Server.Import`); `api` never imports `ui`. Neither package
registers `/` or `/health`, so a host such as `exp-api` can own them. The root
`banktx` package, the format packages and `cmd/bank-tx` import neither `api` nor
`ui` nor `github.com/muly/api`, so importing the library stays dependency-free.

### Run locally

```
go run ./cmd/bank-tx-api              # http://localhost:8080 (JSON API + UI)
API_ONLY=true go run ./cmd/bank-tx-api # JSON API only, no UI
PORT=9090 go run ./cmd/bank-tx-api
```

Open <http://localhost:8080/tx/upload> to upload a statement in the browser,
then <http://localhost:8080/tx> to see the stored transactions.

### Docker / Cloud Run

```
docker build -t bank-tx-api .
docker run --rm -p 8080:8080 bank-tx-api

gcloud run deploy bank-tx-api --source . --region <region>
```

### App Engine Standard

`app.yaml` deploys the same `cmd/bank-tx-api` server as the App Engine
service `bank-tx` (runtime `go125`), with `STORE=firestore`:

```
gcloud app deploy app.yaml
```

On App Engine the Firestore project is auto-detected from
`GOOGLE_CLOUD_PROJECT`, so `FIRESTORE_PROJECT_ID` does not need to be set.

### Environment variables

| Variable | Default | Meaning |
| --- | --- | --- |
| `PORT` | `8080` | listen port |
| `STORE` | `memory` | `memory` (no credentials needed; data is lost on restart) or `firestore` (muly/api's Firestore store) |
| `FIRESTORE_PROJECT_ID` | | GCP project for `STORE=firestore`; falls back to `GOOGLE_CLOUD_PROJECT`, then `GCP_PROJECT`, then application default credentials |
| `FIRESTORE_DATABASE_ID` | `(default)` | optional named Firestore database |
| `API_ONLY` | `false` | `true` serves only the JSON API (no `/tx` UI); `/` then redirects to `/api/tx` |

### JSON API endpoints (`api` package)

| Method & path | Description |
| --- | --- |
| `GET /api/sources` | supported upload sources |
| `POST /api/tx/upload?source=<source>[&dry_run=true]` | parse a statement and store its transactions. Body is `multipart/form-data` with a `file` field (optional `source` and `dry_run` fields) or the raw file. `source` is one of `bofa_cc`, `bofa_chk`, `bofa_sav`, `td`, `bofa_chk_csv`, `bofa_cc_csv`. `dry_run=true` parses without saving. Re-uploading the same statement reports the transactions as duplicates and does not store them twice. |
| `GET /api/tx` | list stored transactions (muly/api generic list; `?<field>=<value>` equality filters such as `?source=td`, optional `?page_size=` pagination). Returns `[{"metadata":{"id":...},"data":{...}}]`. |
| `POST /api/tx` | create one transaction (muly/api generic create) |
| `GET /api/tx/{id}` | get one transaction |
| `PATCH /api/tx/{id}` | partial update |
| `DELETE /api/tx/{id}` | delete |
| `GET /api/tx/` | redirect to `/api/tx` |

```
curl -F file=@stmt.csv "http://localhost:8080/api/tx/upload?source=bofa_chk_csv"
curl --data-binary @statement.txt "http://localhost:8080/api/tx/upload?source=td&dry_run=true"
curl "http://localhost:8080/api/tx?source=td"
```

Each stored transaction gets a deterministic ID (`tx_` + hash of source, account,
dates, description, reference number, amount and an occurrence index for
identical repeats), which is what makes re-uploads idempotent. Dates are stored
as `YYYY-MM-DD` strings.

### UI endpoints (`ui` package)

| Method & path | Description |
| --- | --- |
| `GET /tx` | transaction list page. `?source=` filters by source and `?q=` searches description, reference, address, account, section and ID. With `HX-Request: true` only the table partial is returned (live filtering). |
| `GET /tx/upload` | upload form |
| `POST /tx/upload` | upload a statement from the form (multipart `file`, `source`, `dry_run`). With `HX-Request: true` only the result partial is returned; otherwise a full result page. |
| `GET /tx/{id}` | transaction detail page |
| `DELETE /tx/{id}` | delete (HTMX `hx-delete` inline delete); `200` with an empty body so the row is swapped out |
| `POST /tx/{id}/delete` | delete from a plain HTML form (no-JavaScript fallback); redirects back to the list |
| `GET /tx/` | redirect to `/tx` |

HTMX is loaded once in `ui/templates/layout.html` from
`https://unpkg.com/htmx.org`2.0.4`. Every HTMX action has a plain link or form
fallback, so the UI still works with JavaScript disabled.

### Standalone-only endpoints (`cmd/bank-tx-api`)

| Method & path | Description |
| --- | --- |
| `GET /` | redirect to `/tx` (or `/api/tx` with `API_ONLY=true`) |
| `GET /health` | `{"status":"ok"}` for Cloud Run / App Engine readiness checks |

### Mounting in another application

```go
import (
    banktxapi "github.com/muly/bank-tx/api"
    banktxui "github.com/muly/bank-tx/ui"
)

store := ... // any github.com/muly/api/db.Store (memory, Firestore, or your own, e.g. SQLite)

mux := http.NewServeMux()
banktxapi.NewServer(store).AddHandlers(mux)                  // JSON: /api/tx..., /api/sources
banktxui.NewServer(store, banktxui.WithHeader(...)).AddHandlers(mux) // HTML: /tx... (optional)
mux.HandleFunc("GET /{$}", ...)                              // the host owns "/"
mux.Handle("GET /health", banktxapi.HealthHandler())         // and "/health"
```

A nil store makes `NewServer` use `db.NewMemoryStore()`. Stored transactions
live in the muly/api table (Firestore collection) `tx`.

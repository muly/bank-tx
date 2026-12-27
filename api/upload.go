package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/muly/api/db"
	banktx "github.com/muly/bank-tx"
)

// SourceInfo describes a supported upload source.
type SourceInfo struct {
	Source      banktx.Source `json:"source"`
	Description string        `json:"description"`
}

// Sources returns the supported upload sources with descriptions.
func Sources() []SourceInfo {
	desc := map[banktx.Source]string{
		banktx.SourceBofACCText:  "Bank of America credit card statement (plain text)",
		banktx.SourceBofAChkText: "Bank of America checking statement (plain text)",
		banktx.SourceTDText:          "TD Bank checking statement (plain text)",
		banktx.SourceSynchronyCCText: "Synchrony credit card statement (plain text)",
		banktx.SourceBofAChkCSV: "Bank of America checking CSV export",
		banktx.SourceBofACCCSV:  "Bank of America credit card CSV export",
	}
	out := make([]SourceInfo, 0, len(banktx.Sources()))
	for _, s := range banktx.Sources() {
		out = append(out, SourceInfo{Source: s, Description: desc[s]})
	}
	return out
}

// StatementSummary is the statement-level information returned by an upload.
type StatementSummary struct {
	Account          string   `json:"account,omitempty"`
	PeriodStart      string   `json:"period_start,omitempty"`
	PeriodEnd        string   `json:"period_end,omitempty"`
	BeginningBalance *float64 `json:"beginning_balance,omitempty"`
	EndingBalance    *float64 `json:"ending_balance,omitempty"`
}

// UploadResult is the JSON response of POST /api/tx/upload.
type UploadResult struct {
	Source       banktx.Source    `json:"source"`
	Filename     string           `json:"filename,omitempty"`
	DryRun       bool             `json:"dry_run"`
	Parsed       int              `json:"parsed"`
	Created      int              `json:"created"`
	Duplicates   int              `json:"duplicates"`
	Statement    StatementSummary `json:"statement"`
	Transactions []TxRecord       `json:"transactions"`
}

// UploadError is an error from Import that carries the HTTP status a client
// should receive (400 for a missing/unknown source, 422 for a statement that
// cannot be parsed). Other errors from Import are storage failures (500).
type UploadError struct {
	Status  int
	Message string
}

func (e *UploadError) Error() string { return e.Message }

// StatusCode returns the HTTP status for err: the UploadError status, or
// 500 for any other error.
func StatusCode(err error) int {
	var ue *UploadError
	if errors.As(err, &ue) {
		return ue.Status
	}
	return http.StatusInternalServerError
}

func uploadErr(status int, format string, a ...any) error {
	return &UploadError{Status: status, Message: fmt.Sprintf(format, a...)}
}

// handleUpload handles POST /api/tx/upload.
//
// The statement is sent either as multipart/form-data (field "file", optional
// fields "source" and "dry_run") or as the raw request body. The source may
// also be given as the ?source= query parameter (bofa_cc, bofa_chk, bofa_sav, td, synchrony_cc, bofa_chk_csv,
// bofa_cc_csv). ?dry_run=true (or form field dry_run) parses without saving.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.maxUpload)

	q := r.URL.Query()
	source := strings.TrimSpace(q.Get("source"))
	dryRun, err := parseBool(q.Get("dry_run"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad request", "invalid dry_run value")
		return
	}

	var (
		data     []byte
		filename string
	)
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		if err := r.ParseMultipartForm(s.maxUpload); err != nil {
			status := http.StatusBadRequest
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				status = http.StatusRequestEntityTooLarge
			}
			writeJSONError(w, status, "bad request", "invalid multipart form: "+err.Error())
			return
		}
		if source == "" {
			source = strings.TrimSpace(r.FormValue("source"))
		}
		if !dryRun && r.FormValue("dry_run") != "" {
			dryRun, err = parseBool(r.FormValue("dry_run"))
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "bad request", "invalid dry_run value")
				return
			}
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "bad request", `missing multipart field "file"`)
			return
		}
		defer f.Close()
		filename = hdr.Filename
		data, err = io.ReadAll(f)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "bad request", "could not read uploaded file")
			return
		}
	} else {
		data, err = io.ReadAll(r.Body)
		if err != nil {
			status := http.StatusBadRequest
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				status = http.StatusRequestEntityTooLarge
			}
			writeJSONError(w, status, "bad request", "could not read request body")
			return
		}
	}

	res, err := s.Import(r.Context(), banktx.Source(source), bytes.NewReader(data), dryRun)
	if err != nil {
		var ue *UploadError
		if errors.As(err, &ue) {
			writeJSONError(w, ue.Status, http.StatusText(ue.Status), ue.Message)
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "internal error", "could not store transactions")
		return
	}
	res.Filename = filename
	writeJSON(w, http.StatusOK, res)
}

func parseBool(v string) (bool, error) {
	if v == "" {
		return false, nil
	}
	return strconv.ParseBool(v)
}

// Import parses a statement of the given source and stores its transactions
// (unless dryRun is true). Transactions whose deterministic ID already exists
// are counted as duplicates and left unchanged.
func (s *Server) Import(ctx context.Context, source banktx.Source, r io.Reader, dryRun bool) (*UploadResult, error) {
	if source == "" {
		return nil, uploadErr(http.StatusBadRequest, "missing source (supported: %s)", joinSources())
	}
	if !source.Valid() {
		return nil, uploadErr(http.StatusBadRequest, "unknown source %q (supported: %s)", source, joinSources())
	}
	stmt, err := banktx.Parse(source, r)
	if err != nil {
		if errors.Is(err, banktx.ErrUnknownSource) {
			return nil, uploadErr(http.StatusBadRequest, "%v", err)
		}
		return nil, uploadErr(http.StatusUnprocessableEntity, "could not parse %s statement: %v", source, err)
	}

	res := &UploadResult{
		Source:       source,
		DryRun:       dryRun,
		Parsed:       len(stmt.Transactions),
		Transactions: make([]TxRecord, 0, len(stmt.Transactions)),
		Statement: StatementSummary{
			Account:     stmt.Account,
			PeriodStart: dayString(stmt.PeriodStartDate),
			PeriodEnd:   dayString(stmt.PeriodEndDate),
		},
	}
	if stmt.HasBeginningBalance {
		b := stmt.BeginningBalance
		res.Statement.BeginningBalance = &b
	}
	if stmt.HasEndingBalance {
		e := stmt.EndingBalance
		res.Statement.EndingBalance = &e
	}

	seen := map[string]int{}
	for _, t := range stmt.Transactions {
		rec := NewTxRecord(t, 0)
		k := occurrenceKey(rec)
		rec = NewTxRecord(t, seen[k])
		seen[k]++

		if !dryRun {
			_, err := s.store.Create(ctx, TableName, rec.ID, &rec)
			switch {
			case err == nil:
				res.Created++
			case errors.Is(err, db.ErrAlreadyExists):
				res.Duplicates++
			default:
				return nil, fmt.Errorf("store transaction %s: %w", rec.ID, err)
			}
		}
		res.Transactions = append(res.Transactions, rec)
	}
	return res, nil
}

func joinSources() string {
	var parts []string
	for _, s := range banktx.Sources() {
		parts = append(parts, string(s))
	}
	return strings.Join(parts, ", ")
}

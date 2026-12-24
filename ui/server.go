// Package ui serves the bank-tx browser UI: thin Go html/template pages
// with HTMX (https://htmx.org) for live filtering, inline upload results and
// inline delete. Every HTMX interaction also works without JavaScript
// through plain links and forms.
//
// It renders HTML only and registers only "/tx" and "/tx/..." routes. The
// pure JSON API lives in github.com/muly/bank-tx/api; this package imports
// it for the Record model (api.TxRecord) and the statement import logic
// (api.Server.Import), and never serves JSON endpoints itself.
//
// Persistence goes through muly/api's db.Store interface, the same store
// the api package uses. A nil store uses db.NewMemoryStore().
package ui

import (
	"errors"
	"html/template"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/muly/api/common"
	"github.com/muly/api/db"
	banktxapi "github.com/muly/bank-tx/api"
)

// Header and Nav are aliases of muly/api's common header types, used for the
// page title and navigation links.
type (
	Header = common.Header
	Nav    = common.Nav
)

// DefaultHeader is the navigation used when WithHeader is not given.
func DefaultHeader() Header {
	return Header{
		Title: Nav{Text: "bank-tx", Hyperlink: "/tx"},
		NavList: []Nav{
			{Text: "Transactions", Hyperlink: "/tx"},
			{Text: "Upload statement", Hyperlink: "/tx/upload"},
			{Text: "API (JSON)", Hyperlink: "/api/tx"},
		},
	}
}

// Server holds the HTML UI handlers for bank-tx.
type Server struct {
	store     db.Store
	importer  *banktxapi.Server
	header    Header
	maxUpload int64

	listTmpl   *template.Template
	tableTmpl  *template.Template
	detailTmpl *template.Template
	uploadTmpl *template.Template
	resultTmpl *template.Template
}

// Option customizes a Server.
type Option func(*Server)

// WithHeader sets the page title and navigation links (default DefaultHeader()).
func WithHeader(h Header) Option {
	return func(s *Server) { s.header = h }
}

// WithMaxUploadBytes sets the maximum accepted upload size (default 32 MiB).
func WithMaxUploadBytes(n int64) Option {
	return func(s *Server) {
		if n > 0 {
			s.maxUpload = n
		}
	}
}

// NewServer returns a UI Server backed by store. A nil store uses
// db.NewMemoryStore().
func NewServer(store db.Store, opts ...Option) *Server {
	if store == nil {
		store = db.NewMemoryStore()
	}
	s := &Server{
		store:     store,
		header:    DefaultHeader(),
		maxUpload: 32 << 20,
	}
	for _, o := range opts {
		o(s)
	}
	s.importer = banktxapi.NewServer(store, banktxapi.WithMaxUploadBytes(s.maxUpload))
	s.listTmpl = parseTemplates("list.html", "layout.html", "list.html", "table.html")
	s.tableTmpl = parseTemplates("table.html", "table.html")
	s.detailTmpl = parseTemplates("detail.html", "layout.html", "detail.html")
	s.uploadTmpl = parseTemplates("upload.html", "layout.html", "upload.html", "upload_result.html")
	s.resultTmpl = parseTemplates("upload_result.html", "layout.html", "upload_result.html", "table.html")
	return s
}

// Store returns the store backing the server.
func (s *Server) Store() db.Store { return s.store }

// Handler returns an http.Handler serving only the UI routes registered by
// AddHandlers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.AddHandlers(mux)
	return mux
}

// AddHandlers registers the bank-tx UI routes on mux, so another application
// can mount them. It registers only "/tx" and "/tx/..." paths, and never
// "/", "/health" or any "/api/..." route:
//
//	GET  /tx                 transaction list page (?source=, ?q= filters);
//	                         with HX-Request: true, only the table partial
//	GET  /tx/upload          upload form
//	POST /tx/upload          upload a statement (multipart form); with
//	                         HX-Request: true, only the result partial
//	GET  /tx/{id}            transaction detail page
//	DELETE /tx/{id}          delete (HTMX inline delete); responds 200 with an empty body
//	POST /tx/{id}/delete     delete (no-JavaScript form fallback); redirects to /tx
//	GET  /tx/                redirect to /tx
func (s *Server) AddHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /tx", s.handleList)
	mux.HandleFunc("GET /tx/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/tx", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /tx/upload", s.handleUploadPage)
	mux.HandleFunc("POST /tx/upload", s.handleUploadSubmit)
	mux.HandleFunc("GET /tx/{id}", s.handleDetail)
	mux.HandleFunc("DELETE /tx/{id}", s.handleDelete)
	mux.HandleFunc("POST /tx/{id}/delete", s.handleDeleteFallback)
}

// isHTMX reports whether the request was issued by HTMX.
func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

type pageData struct {
	Header Header
	Title  string
}

type listData struct {
	pageData
	Sources []banktxapi.SourceInfo
	Table   tableData
}

type tableData struct {
	Rows     []banktxapi.TxRecord
	Total    int
	Source   string
	Query    string
	Filtered bool
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	recs, err := listRecords(r.Context(), s.store)
	if err != nil {
		log.Printf("ui: list transactions: %v", err)
		http.Error(w, "could not load transactions", http.StatusInternalServerError)
		return
	}
	table := tableData{
		Rows:     filterRecords(recs, source, q),
		Total:    len(recs),
		Source:   source,
		Query:    q,
		Filtered: source != "" || q != "",
	}
	if isHTMX(r) {
		s.render(w, s.tableTmpl, "table.html", table)
		return
	}
	s.render(w, s.listTmpl, "list.html", listData{
		pageData: pageData{Header: s.header, Title: "Transactions"},
		Sources:  banktxapi.Sources(),
		Table:    table,
	})
}

type detailData struct {
	pageData
	Tx banktxapi.TxRecord
}

func (s *Server) handleDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := getRecord(r.Context(), s.store, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) || errors.Is(err, db.ErrInvalidArg) {
			http.Error(w, "transaction not found", http.StatusNotFound)
			return
		}
		log.Printf("ui: get transaction %s: %v", id, err)
		http.Error(w, "could not load transaction", http.StatusInternalServerError)
		return
	}
	s.render(w, s.detailTmpl, "detail.html", detailData{
		pageData: pageData{Header: s.header, Title: "Transaction"},
		Tx:       rec,
	})
}

// handleDelete deletes a transaction for HTMX (hx-delete) and responds 200
// with an empty body, so HTMX swaps the row out.
func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.Delete(r.Context(), banktxapi.TableName, id); err != nil && !errors.Is(err, db.ErrNotFound) {
		log.Printf("ui: delete transaction %s: %v", id, err)
		http.Error(w, "could not delete transaction", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleDeleteFallback deletes a transaction from a plain HTML form and
// redirects back to the list (keeping the list filters, if the form sent them).
func (s *Server) handleDeleteFallback(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.Delete(r.Context(), banktxapi.TableName, id); err != nil && !errors.Is(err, db.ErrNotFound) {
		log.Printf("ui: delete transaction %s: %v", id, err)
		http.Error(w, "could not delete transaction", http.StatusInternalServerError)
		return
	}
	to := "/tx"
	if back := r.FormValue("back"); strings.HasPrefix(back, "/tx") && !strings.HasPrefix(back, "//") {
		to = back
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

type uploadData struct {
	pageData
	Sources []banktxapi.SourceInfo
}

func (s *Server) handleUploadPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, s.uploadTmpl, "upload.html", uploadData{
		pageData: pageData{Header: s.header, Title: "Upload a statement"},
		Sources:  banktxapi.Sources(),
	})
}

type uploadResultData struct {
	pageData
	Error  string
	Status int
	Result *banktxapi.UploadResult
}

// handleUploadSubmit handles the upload form (POST /tx/upload). With HTMX it
// returns the result partial; without JavaScript it returns a full page.
func (s *Server) handleUploadSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.maxUpload)
	data := uploadResultData{pageData: pageData{Header: s.header, Title: "Upload result"}}

	var (
		res    *banktxapi.UploadResult
		status = http.StatusOK
	)
	if err := r.ParseMultipartForm(s.maxUpload); err != nil {
		status = http.StatusBadRequest
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			status = http.StatusRequestEntityTooLarge
		}
		data.Error = "invalid upload form: " + err.Error()
	} else if f, hdr, err := r.FormFile("file"); err != nil {
		status = http.StatusBadRequest
		data.Error = `please choose a statement file (form field "file")`
	} else {
		defer f.Close()
		content, err := io.ReadAll(f)
		if err != nil {
			status = http.StatusBadRequest
			data.Error = "could not read the uploaded file"
		} else {
			dryRun, _ := strconv.ParseBool(r.FormValue("dry_run"))
			res, err = s.importer.Import(r.Context(), banktxSource(r.FormValue("source")), strings.NewReader(string(content)), dryRun)
			if err != nil {
				status = banktxapi.StatusCode(err)
				data.Error = err.Error()
				if status == http.StatusInternalServerError {
					log.Printf("ui: import: %v", err)
					data.Error = "could not store transactions"
				}
			} else {
				res.Filename = hdr.Filename
			}
		}
	}
	data.Status = status
	data.Result = res

	if isHTMX(r) {
		// HTMX swaps error responses too only if configured; return 200 with
		// the error shown in the partial so the message is always visible.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := s.resultTmpl.ExecuteTemplate(w, "upload_result.html", data); err != nil {
			log.Printf("ui: render upload result: %v", err)
		}
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.resultTmpl.ExecuteTemplate(w, "upload_result_page", data); err != nil {
		log.Printf("ui: render upload result page: %v", err)
	}
}

func (s *Server) render(w http.ResponseWriter, t *template.Template, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("ui: render %s: %v", name, err)
	}
}

// Package api serves bank-tx as a pure JSON HTTP API on top of
// github.com/muly/api v0.2.4: muly/api's generic CRUD handlers for stored
// transactions, plus a statement upload endpoint that parses with the
// banktx library.
//
// It contains no HTML templates and registers no UI routes; the browser UI
// lives in github.com/muly/bank-tx/ui, which imports this package for the
// Record model and import logic. The root banktx package and the
// cmd/bank-tx CLI depend on neither, so importing github.com/muly/bank-tx
// as a library stays free of the muly/api dependency graph.
//
// Persistence goes through muly/api's db.Store interface. A nil store uses
// db.NewMemoryStore(); cmd/bank-tx-api can use muly/api's Firestore store.
package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	mulyapi "github.com/muly/api/api"
	"github.com/muly/api/db"
)

// Version is reported by health endpoints.
const Version = "0.3.0-dev"

// maxBodyBytes limits how much of a POST /api/tx body is buffered to compute
// a deterministic ID (the generic handler then reads the same body).
const maxBodyBytes = 1 << 20

// Server holds the JSON API handlers for bank-tx.
type Server struct {
	store     db.Store
	env       mulyapi.HandlerEnv
	maxUpload int64
}

// Option customizes a Server.
type Option func(*Server)

// WithMaxUploadBytes sets the maximum accepted upload size (default 32 MiB).
func WithMaxUploadBytes(n int64) Option {
	return func(s *Server) {
		if n > 0 {
			s.maxUpload = n
		}
	}
}

// NewServer returns a Server backed by store. A nil store uses
// db.NewMemoryStore().
func NewServer(store db.Store, opts ...Option) *Server {
	if store == nil {
		store = db.NewMemoryStore()
	}
	s := &Server{
		store:     store,
		env:       mulyapi.HandlerEnv{Store: store},
		maxUpload: 32 << 20,
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Store returns the store backing the server.
func (s *Server) Store() db.Store { return s.store }

// Handler returns an http.Handler serving only the JSON routes registered
// by AddHandlers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.AddHandlers(mux)
	return mux
}

// HealthHandler responds with {"status":"ok",...}. It is exported so a host
// application (or cmd/bank-tx-api) can mount it wherever it likes, e.g. at
// "/health". AddHandlers does not register it.
func HealthHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"service": "bank-tx-api",
			"version": Version,
		})
	}
}

// AddHandlers registers the bank-tx JSON API routes on mux, so another
// application can mount them. It registers only paths under /api/tx and
// /api/sources, and never "/", "/health" or any "/tx..." UI route:
//
//	GET  /api/sources           supported upload sources
//	GET  /api/tx                list (muly/api generic; ?field=value filters, ?page_size= pagination)
//	POST /api/tx                create one transaction (muly/api generic)
//	GET  /api/tx/{id}           get one (muly/api generic)
//	PATCH /api/tx/{id}          partial update (muly/api generic)
//	DELETE /api/tx/{id}         delete (muly/api generic)
//	POST /api/tx/upload         upload and parse a statement (?source=..., ?dry_run=true)
//	GET  /api/tx/               redirect to /api/tx
//
// Every pattern carries an explicit method, so a host mux can register other
// methods on the same paths without a conflict.
func (s *Server) AddHandlers(mux *http.ServeMux) {
	list := mulyapi.GenericAPIHandlerWithEnv[*TxRecord](s.env, http.MethodGet, http.MethodPost)
	byID := mulyapi.GenericAPIByIDHandlerWithEnv[*TxRecord](s.env, http.MethodGet, http.MethodPatch, http.MethodDelete)

	mux.HandleFunc("GET /api/tx", list)
	mux.HandleFunc("POST /api/tx", s.createWithDedupeID(list))
	mux.HandleFunc("POST /api/tx/upload", s.handleUpload)
	// Explicit methods so POST /api/tx/{id} stays free for a host app.
	mux.HandleFunc("GET /api/tx/{id}", byID)
	mux.HandleFunc("PATCH /api/tx/{id}", byID)
	mux.HandleFunc("DELETE /api/tx/{id}", byID)
	mux.HandleFunc("GET /api/tx/{$}", redirect("/api/tx"))

	mux.HandleFunc("GET /api/sources", s.handleSources)
}

func redirect(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, to, http.StatusMovedPermanently)
	}
}

// createWithDedupeID wraps muly/api's generic POST handler. When the request
// has no "ID" header, muly/api would assign a random UUID; instead the body
// is inspected and the deterministic dedupe key is passed in the "ID"
// header, so manually created transactions dedupe like uploaded ones and a
// repeated POST returns 409.
func (s *Server) createWithDedupeID(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("ID") == "" && r.Body != nil {
			body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
			r.Body.Close()
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "bad request", "could not read body")
				return
			}
			if len(body) > maxBodyBytes {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "too large", "request body too large")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			var rec TxRecord
			if json.Unmarshal(body, &rec) == nil && normalizeDates(&rec) == nil {
				r.Header.Set("ID", DedupeKey(rec))
			}
			// Invalid JSON is left for the generic handler to reject.
		}
		next(w, r)
	}
}

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, Sources())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg, detail string) {
	writeJSON(w, status, map[string]string{"message": msg, "error": detail})
}

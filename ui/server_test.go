package ui

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/muly/api/db"
	banktx "github.com/muly/bank-tx"
	banktxapi "github.com/muly/bank-tx/api"
)

func newTestServer(t *testing.T) (*httptest.Server, db.Store) {
	t.Helper()
	store := db.NewMemoryStore()
	ts := httptest.NewServer(NewServer(store).Handler())
	t.Cleanup(ts.Close)
	return ts, store
}

func seed(t *testing.T, store db.Store, file string, source banktx.Source) []banktxapi.TxRecord {
	t.Helper()
	f, err := os.Open("../testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := banktxapi.NewServer(store).Import(context.Background(), source, f, false)
	if err != nil {
		t.Fatal(err)
	}
	return res.Transactions
}

func do(t *testing.T, ts *httptest.Server, method, path string, body io.Reader, contentType string, htmx bool) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func count(t *testing.T, store db.Store) int {
	t.Helper()
	recs, err := listRecords(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	return len(recs)
}

func TestPages(t *testing.T) {
	ts, store := newTestServer(t)
	td := seed(t, store, "td-sample.txt", banktx.SourceTDText)

	for _, p := range []string{"/tx", "/tx/upload", "/tx/" + td[0].ID} {
		resp, b := do(t, ts, "GET", p, nil, "", false)
		if resp.StatusCode != 200 {
			t.Errorf("GET %s = %d: %s", p, resp.StatusCode, b)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s content-type %q", p, ct)
		}
		if !strings.Contains(b, "<!doctype html>") || !strings.Contains(b, "htmx.org@2.0.4") {
			t.Errorf("GET %s is not a full page with HTMX", p)
		}
	}
	_, b := do(t, ts, "GET", "/tx", nil, "", false)
	if !strings.Contains(b, td[0].Description) || !strings.Contains(b, `hx-delete="/tx/`+td[0].ID+`"`) {
		t.Errorf("list page missing transaction or hx-delete: %s", b)
	}
	if !strings.Contains(b, `<form class="inline" method="post" action="/tx/`) {
		t.Errorf("list page missing no-JS delete form")
	}
	_, b = do(t, ts, "GET", "/tx/"+td[0].ID, nil, "", false)
	if !strings.Contains(b, td[0].ID) || !strings.Contains(b, td[0].PostingDate) {
		t.Errorf("detail page missing data: %s", b)
	}
	_, b = do(t, ts, "GET", "/tx/upload", nil, "", false)
	if !strings.Contains(b, `id="uploadForm"`) || !strings.Contains(b, "bofa_chk_csv") || !strings.Contains(b, `hx-post="/tx/upload"`) || !strings.Contains(b, `action="/tx/upload"`) {
		t.Errorf("upload page missing form/HTMX attributes: %s", b)
	}
	resp, _ := do(t, ts, "GET", "/tx/does-not-exist", nil, "", false)
	if resp.StatusCode != 404 {
		t.Errorf("missing detail = %d, want 404", resp.StatusCode)
	}
	resp, _ = do(t, ts, "GET", "/tx/", nil, "", false)
	if resp.StatusCode != 301 || resp.Header.Get("Location") != "/tx" {
		t.Errorf("GET /tx/ = %d -> %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestListFilterHTMXPartial(t *testing.T) {
	ts, store := newTestServer(t)
	td := seed(t, store, "td-sample.txt", banktx.SourceTDText)
	cc := seed(t, store, "bofa-cc.csv", banktx.SourceBofACCCSV)

	// HTMX request: table partial only, no layout.
	resp, b := do(t, ts, "GET", "/tx?source=bofa_cc_csv", nil, "", true)
	if resp.StatusCode != 200 {
		t.Fatalf("htmx filter = %d", resp.StatusCode)
	}
	if strings.Contains(b, "<!doctype html>") || strings.Contains(b, "<header>") || !strings.Contains(b, `id="tx-table"`) {
		t.Errorf("expected table partial, got: %s", b)
	}
	if !strings.Contains(b, cc[0].Description) || strings.Contains(b, td[0].Description) {
		t.Errorf("source filter wrong: %s", b)
	}

	// Search query, case-insensitive substring.
	needle := strings.ToUpper(td[0].Description[:6])
	_, b = do(t, ts, "GET", "/tx?q="+url.QueryEscape(needle), nil, "", true)
	if !strings.Contains(b, td[0].Description) {
		t.Errorf("search %q did not find %q: %s", needle, td[0].Description, b)
	}
	_, b = do(t, ts, "GET", "/tx?q=zzz-no-such-text", nil, "", true)
	if !strings.Contains(b, "No transactions match") {
		t.Errorf("expected no-match message: %s", b)
	}

	// Non-HTMX request with filters: full page with filters applied.
	resp, b = do(t, ts, "GET", "/tx?source=td", nil, "", false)
	if resp.StatusCode != 200 || !strings.Contains(b, "<!doctype html>") || !strings.Contains(b, td[0].Description) || strings.Contains(b, cc[0].Description) {
		t.Errorf("non-JS filtered page wrong (%d): %s", resp.StatusCode, b)
	}
	if !strings.Contains(b, `<option value="td" selected>`) {
		t.Errorf("selected source not preserved: %s", b)
	}
}

func uploadForm(t *testing.T, fields map[string]string, filename string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if filename != "" {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(data)
	}
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestUploadForm(t *testing.T) {
	data, err := os.ReadFile("../testdata/bofa-cc.csv")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("htmx dry run", func(t *testing.T) {
		ts, store := newTestServer(t)
		body, ct := uploadForm(t, map[string]string{"source": "bofa_cc_csv", "dry_run": "true"}, "cc.csv", data)
		resp, b := do(t, ts, "POST", "/tx/upload", body, ct, true)
		if resp.StatusCode != 200 || strings.Contains(b, "<!doctype html>") {
			t.Errorf("htmx upload = %d, want partial: %s", resp.StatusCode, b)
		}
		if !strings.Contains(b, "Dry run:") || !strings.Contains(b, "parsed 11") {
			t.Errorf("dry run result: %s", b)
		}
		if n := count(t, store); n != 0 {
			t.Errorf("dry run stored %d", n)
		}
	})

	t.Run("no-js full page", func(t *testing.T) {
		ts, store := newTestServer(t)
		body, ct := uploadForm(t, map[string]string{"source": "bofa_cc_csv"}, "cc.csv", data)
		resp, b := do(t, ts, "POST", "/tx/upload", body, ct, false)
		if resp.StatusCode != 200 || !strings.Contains(b, "<!doctype html>") {
			t.Errorf("plain upload = %d, want full page: %s", resp.StatusCode, b)
		}
		if !strings.Contains(b, "parsed 11") || !strings.Contains(b, "created 11") {
			t.Errorf("upload result: %s", b)
		}
		if n := count(t, store); n != 11 {
			t.Errorf("stored %d, want 11", n)
		}
		// again: duplicates
		body, ct = uploadForm(t, map[string]string{"source": "bofa_cc_csv"}, "cc.csv", data)
		_, b = do(t, ts, "POST", "/tx/upload", body, ct, true)
		if !strings.Contains(b, "duplicates skipped 11") {
			t.Errorf("re-upload result: %s", b)
		}
	})

	t.Run("errors", func(t *testing.T) {
		ts, _ := newTestServer(t)
		body, ct := uploadForm(t, map[string]string{"source": "wells"}, "x", []byte("x"))
		resp, b := do(t, ts, "POST", "/tx/upload", body, ct, false)
		if resp.StatusCode != 400 || !strings.Contains(b, "unknown source") {
			t.Errorf("unknown source = %d: %s", resp.StatusCode, b)
		}
		body, ct = uploadForm(t, map[string]string{"source": "td"}, "", nil)
		resp, b = do(t, ts, "POST", "/tx/upload", body, ct, true)
		if resp.StatusCode != 200 || !strings.Contains(b, "please choose a statement file") {
			t.Errorf("htmx missing file = %d: %s", resp.StatusCode, b)
		}
		body, ct = uploadForm(t, map[string]string{"source": "bofa_chk_csv"}, "x", []byte("not,a,statement"))
		resp, b = do(t, ts, "POST", "/tx/upload", body, ct, false)
		if resp.StatusCode != 422 || !strings.Contains(b, "could not parse") {
			t.Errorf("unparsable = %d: %s", resp.StatusCode, b)
		}
	})
}

func TestDelete(t *testing.T) {
	ts, store := newTestServer(t)
	td := seed(t, store, "td-sample.txt", banktx.SourceTDText)
	before := count(t, store)

	// HTMX inline delete
	resp, b := do(t, ts, "DELETE", "/tx/"+td[0].ID, nil, "", true)
	if resp.StatusCode != 200 || b != "" {
		t.Errorf("htmx delete = %d %q, want 200 empty", resp.StatusCode, b)
	}
	if n := count(t, store); n != before-1 {
		t.Errorf("after delete %d, want %d", n, before-1)
	}
	// deleting again is idempotent
	resp, _ = do(t, ts, "DELETE", "/tx/"+td[0].ID, nil, "", true)
	if resp.StatusCode != 200 {
		t.Errorf("repeat delete = %d", resp.StatusCode)
	}

	// no-JS form fallback
	form := url.Values{"back": {"/tx?source=td"}}
	resp, _ = do(t, ts, "POST", "/tx/"+td[1].ID+"/delete", strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", false)
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/tx?source=td" {
		t.Errorf("form delete = %d -> %q, want 303 -> /tx?source=td", resp.StatusCode, resp.Header.Get("Location"))
	}
	if n := count(t, store); n != before-2 {
		t.Errorf("after form delete %d, want %d", n, before-2)
	}
	resp, _ = do(t, ts, "GET", "/tx/"+td[1].ID, nil, "", false)
	if resp.StatusCode != 404 {
		t.Errorf("deleted detail = %d, want 404", resp.StatusCode)
	}

	// open redirect protection
	form = url.Values{"back": {"//evil.example"}}
	resp, _ = do(t, ts, "POST", "/tx/"+td[2].ID+"/delete", strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", false)
	if resp.Header.Get("Location") != "/tx" {
		t.Errorf("unsafe back redirected to %q", resp.Header.Get("Location"))
	}
}

func TestNoAPIRoutes(t *testing.T) {
	ts, _ := newTestServer(t)
	for _, p := range []string{"/api/tx", "/api/tx/", "/api/sources", "/", "/health"} {
		resp, _ := do(t, ts, "GET", p, nil, "", false)
		if resp.StatusCode != 404 {
			t.Errorf("GET %s = %d, want 404 (not registered by ui.AddHandlers)", p, resp.StatusCode)
		}
	}
	resp, _ := do(t, ts, "POST", "/api/tx/upload", strings.NewReader(""), "", false)
	if resp.StatusCode != 404 {
		t.Errorf("POST /api/tx/upload = %d, want 404", resp.StatusCode)
	}
}

func TestMountableWithAPI(t *testing.T) {
	store := db.NewMemoryStore()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "host root") })
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "host health") })
	banktxapi.NewServer(store).AddHandlers(mux)
	NewServer(store, WithHeader(Header{Title: Nav{Text: "Custom title"}})).AddHandlers(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	for p, want := range map[string]string{"/": "host root", "/health": "host health"} {
		resp, b := do(t, ts, "GET", p, nil, "", false)
		if resp.StatusCode != 200 || b != want {
			t.Errorf("GET %s = %d %q", p, resp.StatusCode, b)
		}
	}
	for _, p := range []string{"/api/tx", "/tx", "/tx/upload"} {
		resp, _ := do(t, ts, "GET", p, nil, "", false)
		if resp.StatusCode != 200 {
			t.Errorf("GET %s = %d", p, resp.StatusCode)
		}
	}
	_, b := do(t, ts, "GET", "/tx", nil, "", false)
	if !strings.Contains(b, "Custom title") {
		t.Errorf("WithHeader not applied: %s", b)
	}
}

func TestNilStore(t *testing.T) {
	if NewServer(nil).Store() == nil {
		t.Error("nil store")
	}
}

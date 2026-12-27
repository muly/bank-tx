package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/muly/api/db"
)

const bofaCCText = `
Account# 4400 1234 5678 1234
September 12 - October 11, 2024

Account Summary/Payment Information
Previous Balance $1,905.57
Payments and Other Credits -$1,977.21
Purchases and Adjustments $1,121.54
Fees Charged $0.00
Interest Charged $0.00
New Balance Total $1,049.90

Transactions

TransactionDate PostingDate Description ReferenceNumber AccountNumber Amount Total

Payments and Other Credits
09/28 09/30 PAYMENT - THANK YOU 0027 1234 -1,905.57
09/30 10/02 THE HOME DEPOT #1111 TOWN STATE 1579 1234 -55.42
10/08 10/09 COSTCO WHSE #1111 TOWN STATE 6307 1234 -16.22
TOTAL PAYMENTS AND OTHER CREDITS FOR THIS PERIOD -$1,977.21


Purchases and Adjustments
09/13 09/16 ERERE RERE COUNTY SCHOOL FDFDDF-DDFDFD DF 0881 1234 42.75
09/14 09/16 MY HEALTH RERERTDFDF 4912 1234 34.18
09/15 09/16 Subway 12345 SDRE ER 0067 1234 25.48
09/15 09/16 B'S PRODUCE TOWN CITY STATE 9139 1234 4.00
09/19 09/20 WAL-MART #1111, TOWN, STATE 5210 1234 0.98
09/19 09/20 COSTCO WHSE #1111 TOWN STATE 6299 1234 274.90
09/20 09/23 TST*WATERPARK - KIOSK 1 TOWN STATE 3524 1234 14.90
09/20 09/23 TST*WATERPARK - KIOSK 1 TOWN STATE 3557 1234 6.40
09/21 09/23 METRO 111-TOWN N TOWN STATE 5679 1234 46.54
09/22 09/23 Google 122X232 111-2222222 BC 7059 1234 94.23
09/25 09/26 COSTCO WHSE #1111 TOWN STATE 8119 1234 93.49
09/27 09/30 HOMEDEPOT.COM 111-111-1111 BC 8383 1234 54.92
09/30 10/01 LOWES #01878* TOWN STATE 8740 1234 14.73
09/30 10/02 THE HOME DEPOT #3644 TOWN STATE 2309 1234 64.70
10/01 10/02 WHOLEFDS CAR 1111 TOWN STATE 5423 1234 60.10
10/02 10/03 COSTCO WHSE #1206 TOWN STATE 2910 1234 142.13
10/03 10/04 HELLOMONKEY STUDIOS HTTPSWWW.CODECA 6774 1234 27.04
10/05 10/07 MY CHURCH EWWEW WEWEWE 5336 1234 10.00
10/06 10/07 DUNKIN #111111 TOWN STATE 3379 1234 3.64
10/11 10/11 SP HAIR HTTPSWWW.HAIR 0637 1234 106.43
TOTAL PURCHASES AND ADJUSTMENTS FOR THIS PERIOD $1,121.54


Interest Charged
10/11 10/11 INTEREST CHARGED ON PURCHASES 0.00
10/11 10/11 INTEREST CHARGED ON BALANCE TRANSFERS 0.00
10/11 10/11 INTEREST CHARGED ON DIR DEP&CHK CASHADV 0.00
10/11 10/11 INTEREST CHARGED ON BANK CASH ADVANCES 0.00
TOTAL INTEREST CHARGED FOR THIS PERIOD $0.00
	`

func newTestServer(t *testing.T) (*httptest.Server, db.Store) {
	t.Helper()
	store := db.NewMemoryStore()
	ts := httptest.NewServer(NewServer(store).Handler())
	t.Cleanup(ts.Close)
	return ts, store
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func do(t *testing.T, ts *httptest.Server, method, path string, body io.Reader, contentType string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func multipartBody(t *testing.T, fields map[string]string, filename string, data []byte) (*bytes.Buffer, string) {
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

func listCount(t *testing.T, ts *httptest.Server) int {
	t.Helper()
	resp, b := do(t, ts, "GET", "/api/tx", nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/tx = %d: %s", resp.StatusCode, b)
	}
	var recs []struct {
		Metadata db.Metadata    `json:"metadata"`
		Data     map[string]any `json:"data"`
	}
	if err := json.Unmarshal(b, &recs); err != nil {
		t.Fatalf("list decode: %v: %s", err, b)
	}
	return len(recs)
}

func TestUploadAllSources(t *testing.T) {
	cases := []struct {
		source string
		data   func(t *testing.T) []byte
		want   int
	}{
		{"bofa_cc", func(t *testing.T) []byte { return []byte(bofaCCText) }, 27},
		{"bofa_chk", func(t *testing.T) []byte { return fixture(t, "bofa-chk-sample.txt") }, 8},
		{"bofa_sav", func(t *testing.T) []byte { return fixture(t, "bofa-sav-sample.txt") }, 4},
		{"synchrony_cc", func(t *testing.T) []byte { return fixture(t, "synchrony-cc-sample.txt") }, 9},
		{"td", func(t *testing.T) []byte { return fixture(t, "td-sample.txt") }, 11},
		{"bofa_chk_csv", func(t *testing.T) []byte { return fixture(t, "bofa-chk.month2.csv") }, 1},
		{"bofa_cc_csv", func(t *testing.T) []byte { return fixture(t, "bofa-cc.csv") }, 11},
	}
	for _, c := range cases {
		t.Run(c.source, func(t *testing.T) {
			ts, _ := newTestServer(t)
			data := c.data(t)

			// multipart upload, source as query parameter
			body, ct := multipartBody(t, nil, "stmt", data)
			resp, b := do(t, ts, "POST", "/api/tx/upload?source="+c.source, body, ct)
			if resp.StatusCode != 200 {
				t.Fatalf("upload = %d: %s", resp.StatusCode, b)
			}
			var res UploadResult
			if err := json.Unmarshal(b, &res); err != nil {
				t.Fatal(err)
			}
			if res.Parsed != c.want || res.Created != c.want || res.Duplicates != 0 || res.DryRun {
				t.Errorf("parsed=%d created=%d dup=%d dry=%v, want %d created", res.Parsed, res.Created, res.Duplicates, res.DryRun, c.want)
			}
			if len(res.Transactions) != c.want || res.Filename != "stmt" {
				t.Errorf("transactions=%d filename=%q", len(res.Transactions), res.Filename)
			}
			for _, tx := range res.Transactions {
				if !strings.HasPrefix(tx.ID, "tx_") || string(tx.Source) != c.source {
					t.Errorf("bad record %+v", tx)
				}
			}
			if n := listCount(t, ts); n != c.want {
				t.Errorf("stored %d, want %d", n, c.want)
			}

			// re-upload as raw body with source as multipart... raw body, source query: all duplicates
			resp, b = do(t, ts, "POST", "/api/tx/upload?source="+c.source, bytes.NewReader(data), "application/octet-stream")
			if resp.StatusCode != 200 {
				t.Fatalf("re-upload = %d: %s", resp.StatusCode, b)
			}
			_ = json.Unmarshal(b, &res)
			if res.Created != 0 || res.Duplicates != c.want {
				t.Errorf("re-upload created=%d dup=%d, want 0/%d", res.Created, res.Duplicates, c.want)
			}

			// multipart with source as form field
			body, ct = multipartBody(t, map[string]string{"source": c.source}, "stmt", data)
			resp, b = do(t, ts, "POST", "/api/tx/upload", body, ct)
			_ = json.Unmarshal(b, &res)
			if resp.StatusCode != 200 || res.Duplicates != c.want {
				t.Errorf("form-field source: %d %+v", resp.StatusCode, res)
			}
			if n := listCount(t, ts); n != c.want {
				t.Errorf("after re-uploads stored %d, want %d", n, c.want)
			}
		})
	}
}

func TestUploadDryRun(t *testing.T) {
	ts, _ := newTestServer(t)
	data := fixture(t, "td-sample.txt")
	resp, b := do(t, ts, "POST", "/api/tx/upload?source=td&dry_run=true", bytes.NewReader(data), "")
	if resp.StatusCode != 200 {
		t.Fatalf("dry run = %d: %s", resp.StatusCode, b)
	}
	var res UploadResult
	_ = json.Unmarshal(b, &res)
	if !res.DryRun || res.Parsed != 11 || res.Created != 0 || len(res.Transactions) != 11 {
		t.Errorf("unexpected dry run result %+v", res)
	}
	if n := listCount(t, ts); n != 0 {
		t.Errorf("dry run stored %d records", n)
	}

	// dry_run as multipart form field
	body, ct := multipartBody(t, map[string]string{"source": "td", "dry_run": "true"}, "td.txt", data)
	resp, b = do(t, ts, "POST", "/api/tx/upload", body, ct)
	_ = json.Unmarshal(b, &res)
	if resp.StatusCode != 200 || !res.DryRun || res.Parsed != 11 {
		t.Errorf("multipart dry run: %d %s", resp.StatusCode, b)
	}
	if n := listCount(t, ts); n != 0 {
		t.Errorf("multipart dry run stored %d records", n)
	}
}

func TestUploadErrors(t *testing.T) {
	ts, _ := newTestServer(t)
	cases := []struct {
		name, path string
		body       io.Reader
		ct         string
		want       int
	}{
		{"unknown source", "/api/tx/upload?source=wells", strings.NewReader("x"), "", 400},
		{"missing source", "/api/tx/upload", strings.NewReader("x"), "", 400},
		{"bad dry_run", "/api/tx/upload?source=td&dry_run=maybe", strings.NewReader("x"), "", 400},
		{"unparsable csv", "/api/tx/upload?source=bofa_chk_csv", strings.NewReader("not,a,statement\n1,2,3\n"), "", 422},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, b := do(t, ts, "POST", c.path, c.body, c.ct)
			if resp.StatusCode != c.want {
				t.Errorf("status %d, want %d: %s", resp.StatusCode, c.want, b)
			}
			if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("content-type %q", ct)
			}
		})
	}

	// multipart without file field
	body, ct := multipartBody(t, map[string]string{"source": "td"}, "", nil)
	resp, b := do(t, ts, "POST", "/api/tx/upload", body, ct)
	if resp.StatusCode != 400 {
		t.Errorf("missing file: %d %s", resp.StatusCode, b)
	}

	// GET /api/tx/upload falls through to the by-ID route (id "upload").
	resp, _ = do(t, ts, "GET", "/api/tx/upload", nil, "")
	if resp.StatusCode != 404 {
		t.Errorf("GET /api/tx/upload = %d, want 404", resp.StatusCode)
	}
}

func TestUploadRepeatedIdenticalTransactions(t *testing.T) {
	ts, _ := newTestServer(t)
	csv := "Posted Date,Reference Number,Payee,Address,Amount\n" +
		"02/21/2018,111,COFFEE SHOP,TOWN CA,-4\n" +
		"02/21/2018,111,COFFEE SHOP,TOWN CA,-4\n"
	for i, wantCreated := range []int{2, 0} {
		resp, b := do(t, ts, "POST", "/api/tx/upload?source=bofa_cc_csv", strings.NewReader(csv), "")
		var res UploadResult
		_ = json.Unmarshal(b, &res)
		if resp.StatusCode != 200 || res.Parsed != 2 || res.Created != wantCreated {
			t.Fatalf("upload %d: status %d %+v", i, resp.StatusCode, res)
		}
	}
	if n := listCount(t, ts); n != 2 {
		t.Errorf("stored %d, want 2", n)
	}
}

func uploadTD(t *testing.T, ts *httptest.Server) []TxRecord {
	t.Helper()
	resp, b := do(t, ts, "POST", "/api/tx/upload?source=td", bytes.NewReader(fixture(t, "td-sample.txt")), "")
	if resp.StatusCode != 200 {
		t.Fatalf("upload td: %d %s", resp.StatusCode, b)
	}
	var res UploadResult
	_ = json.Unmarshal(b, &res)
	return res.Transactions
}

func TestCRUD(t *testing.T) {
	ts, _ := newTestServer(t)
	recs := uploadTD(t, ts)
	id := recs[0].ID

	// GET by id
	resp, b := do(t, ts, "GET", "/api/tx/"+id, nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("GET by id = %d: %s", resp.StatusCode, b)
	}
	var got TxRecord
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.Description != recs[0].Description || got.PostingDate != recs[0].PostingDate {
		t.Errorf("got %+v, want %+v", got, recs[0])
	}

	// list filter
	resp, b = do(t, ts, "GET", "/api/tx?source=td", nil, "")
	if resp.StatusCode != 200 || !strings.Contains(string(b), id) {
		t.Errorf("filter: %d %s", resp.StatusCode, b)
	}
	resp, b = do(t, ts, "GET", "/api/tx?source=bofa_cc", nil, "")
	if resp.StatusCode != 200 || strings.Contains(string(b), id) {
		t.Errorf("filter excluding: %d %s", resp.StatusCode, b)
	}
	resp, b = do(t, ts, "GET", "/api/tx?page_size=2", nil, "")
	if resp.StatusCode != 200 || !strings.Contains(string(b), "next_page_token") {
		t.Errorf("pagination: %d %s", resp.StatusCode, b)
	}

	// PATCH
	resp, b = do(t, ts, "PATCH", "/api/tx/"+id, strings.NewReader(`{"description":"edited"}`), "application/json")
	if resp.StatusCode != 200 {
		t.Fatalf("PATCH = %d: %s", resp.StatusCode, b)
	}
	_, b = do(t, ts, "GET", "/api/tx/"+id, nil, "")
	_ = json.Unmarshal(b, &got)
	if got.Description != "edited" || got.Amount != recs[0].Amount {
		t.Errorf("after patch %+v", got)
	}
	resp, _ = do(t, ts, "PATCH", "/api/tx/"+id, strings.NewReader(`{"posting_date":"not-a-date"}`), "application/json")
	if resp.StatusCode != 400 {
		t.Errorf("PATCH bad date = %d, want 400", resp.StatusCode)
	}

	// POST create (deterministic ID, duplicate -> 409)
	payload := `{"source":"td","description":"manual entry","amount":-12.5,"posting_date":"2024-01-02T00:00:00Z"}`
	resp, b = do(t, ts, "POST", "/api/tx", strings.NewReader(payload), "application/json")
	if resp.StatusCode != 201 {
		t.Fatalf("POST = %d: %s", resp.StatusCode, b)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b, &created)
	if !strings.HasPrefix(created.ID, "tx_") {
		t.Errorf("POST id %q, want deterministic tx_ id", created.ID)
	}
	resp, b = do(t, ts, "POST", "/api/tx", strings.NewReader(`{"source":"td","description":"manual entry","amount":-12.5,"posting_date":"2024-01-02"}`), "application/json")
	if resp.StatusCode != 409 {
		t.Errorf("duplicate POST = %d, want 409: %s", resp.StatusCode, b)
	}
	_, b = do(t, ts, "GET", "/api/tx/"+created.ID, nil, "")
	_ = json.Unmarshal(b, &got)
	if got.PostingDate != "2024-01-02" {
		t.Errorf("normalized posting_date = %q", got.PostingDate)
	}
	resp, _ = do(t, ts, "POST", "/api/tx", strings.NewReader(`{"amount":1}`), "application/json")
	if resp.StatusCode != 400 {
		t.Errorf("POST without description = %d, want 400", resp.StatusCode)
	}

	// DELETE
	resp, _ = do(t, ts, "DELETE", "/api/tx/"+id, nil, "")
	if resp.StatusCode != 204 {
		t.Errorf("DELETE = %d, want 204", resp.StatusCode)
	}
	resp, _ = do(t, ts, "GET", "/api/tx/"+id, nil, "")
	if resp.StatusCode != 404 {
		t.Errorf("GET deleted = %d, want 404", resp.StatusCode)
	}
	resp, _ = do(t, ts, "DELETE", "/api/tx/"+id, nil, "")
	if resp.StatusCode != 404 {
		t.Errorf("DELETE missing = %d, want 404", resp.StatusCode)
	}
	resp, _ = do(t, ts, "PUT", "/api/tx/"+recs[1].ID, nil, "")
	if resp.StatusCode != 405 {
		t.Errorf("PUT = %d, want 405", resp.StatusCode)
	}
}

// TestNoUIRoutes verifies that the JSON API package registers no UI routes,
// and no "/" or "/health".
func TestNoUIRoutes(t *testing.T) {
	ts, _ := newTestServer(t)
	for _, p := range []string{"/tx", "/tx/", "/tx/upload", "/tx/some-id", "/", "/health", "/api/health"} {
		resp, b := do(t, ts, "GET", p, nil, "")
		if resp.StatusCode != 404 {
			t.Errorf("GET %s = %d, want 404 (not registered by api.AddHandlers): %s", p, resp.StatusCode, b)
		}
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(ts.URL + "/api/tx/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 301 || resp.Header.Get("Location") != "/api/tx" {
		t.Errorf("GET /api/tx/ = %d -> %q, want 301 -> /api/tx", resp.StatusCode, resp.Header.Get("Location"))
	}
}

// TestResponsesAreJSON verifies that API responses are JSON, never HTML.
func TestResponsesAreJSON(t *testing.T) {
	ts, _ := newTestServer(t)
	recs := uploadTD(t, ts)
	for _, p := range []string{"/api/tx", "/api/tx/" + recs[0].ID, "/api/sources"} {
		resp, _ := do(t, ts, "GET", p, nil, "")
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("GET %s content-type %q, want application/json", p, ct)
		}
	}
}

// TestMountable checks that a host application can mount bank-tx handlers
// next to its own "/", "/health" and other routes without conflicts.
func TestMountable(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "host root") })
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "host health") })
	mux.HandleFunc("GET /api/receipt", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "receipts") })
	NewServer(nil).AddHandlers(mux) // nil store -> memory store

	ts := httptest.NewServer(mux)
	defer ts.Close()
	for p, want := range map[string]string{"/": "host root", "/health": "host health", "/api/receipt": "receipts"} {
		resp, b := do(t, ts, "GET", p, nil, "")
		if resp.StatusCode != 200 || string(b) != want {
			t.Errorf("GET %s = %d %q, want %q", p, resp.StatusCode, b, want)
		}
	}
	resp, _ := do(t, ts, "GET", "/api/tx", nil, "")
	if resp.StatusCode != 200 {
		t.Errorf("GET /api/tx = %d", resp.StatusCode)
	}
	resp, _ = do(t, ts, "GET", "/tx", nil, "")
	if resp.StatusCode != 404 {
		t.Errorf("GET /tx = %d, want 404", resp.StatusCode)
	}
	resp, b := do(t, ts, "GET", "/api/health", nil, "")
	if resp.StatusCode != 404 {
		t.Errorf("GET /api/health on mounted mux = %d %s, want 404 (not registered by AddHandlers)", resp.StatusCode, b)
	}

	hw := httptest.NewRecorder()
	HealthHandler()(hw, httptest.NewRequest("GET", "/health", nil))
	if hw.Code != 200 || !strings.Contains(hw.Body.String(), `"status":"ok"`) {
		t.Errorf("HealthHandler = %d %s", hw.Code, hw.Body.String())
	}
}

func TestNilStoreDefaultsToMemory(t *testing.T) {
	s := NewServer(nil, WithMaxUploadBytes(1024))
	if s.Store() == nil {
		t.Fatal("nil store")
	}
	if s.maxUpload != 1024 {
		t.Errorf("maxUpload = %d", s.maxUpload)
	}
}

func TestDedupeKeyStable(t *testing.T) {
	a := TxRecord{Source: "td", Description: "A  B", Amount: -1, PostingDate: "2024-01-01"}
	b := TxRecord{Source: "td", Description: "A B", Amount: -1.001, PostingDate: "2024-01-01"}
	if DedupeKey(a) != DedupeKey(a) || DedupeKey(a) != DedupeKey(b) {
		t.Error("dedupe key not stable under whitespace/rounding")
	}
	b.Occurrence = 1
	if DedupeKey(a) == DedupeKey(b) {
		t.Error("occurrence should change key")
	}
}

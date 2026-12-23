package bofa_chk

import (
	"os"
	"strings"
	"testing"
	"time"
)

func parseFile(t *testing.T, name string) *Statement {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := Parse(f)
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	return s
}

// Ported from exp-api api/tx/bofa-chk_test.go: the sample export has the
// beginning-balance row plus one ATM withdrawal.
func TestParseSampleExports(t *testing.T) {
	for _, tc := range []struct {
		file string
		date time.Time
	}{
		{"../testdata/bofa-chk.month2.csv", time.Date(2018, 2, 20, 0, 0, 0, 0, time.UTC)},
		{"../testdata/bofa-chk.month3.csv", time.Date(2018, 3, 20, 0, 0, 0, 0, time.UTC)},
	} {
		s := parseFile(t, tc.file)
		if len(s.Transactions) != 2 {
			t.Fatalf("%s: got %d rows, want 2", tc.file, len(s.Transactions))
		}
		if !s.Transactions[0].IsBalanceRow() {
			t.Errorf("%s: first row should be the beginning balance row: %+v", tc.file, s.Transactions[0])
		}
		tx := s.Transactions[1]
		if !tx.Date.Equal(tc.date) || tx.Amount != -60 || !tx.HasAmount || tx.RunningBalance != 88.27 {
			t.Errorf("%s: unexpected transaction %+v", tc.file, tx)
		}
		if !s.HasBeginningBalance || s.BeginningBalance != 148.27 {
			t.Errorf("%s: beginning balance = %v (has=%v), want 148.27", tc.file, s.BeginningBalance, s.HasBeginningBalance)
		}
		if !s.HasEndingBalance || s.EndingBalance != 88.27 {
			t.Errorf("%s: ending balance = %v (has=%v), want 88.27", tc.file, s.EndingBalance, s.HasEndingBalance)
		}
	}
}

// A full BofA download has summary lines before the table, quoted fields with
// commas, and CRLF line endings.
const download = "\ufeffDescription,,Summary Amt.\r\n" +
	"Beginning balance as of 08/01/2026,,\"1,234.56\"\r\n" +
	"Total credits,,\"2,000.00\"\r\n" +
	"Total debits,,\"-1,534.56\"\r\n" +
	"Ending balance as of 08/31/2026,,\"1,700.00\"\r\n" +
	"\r\n" +
	"Date,Description,Amount,Running Bal.\r\n" +
	"08/01/2026,Beginning balance as of 08/01/2026,,\"1,234.56\"\r\n" +
	"08/03/2026,\"CHECKCARD 0802 COSTCO WHSE #1234 APEX, NC\",\"-534.56\",700.00\r\n" +
	"08/25/2026,\"PAYROLL DES:DIRECT DEP ID:12345\",\"2,000.00\",\"2,700.00\"\r\n" +
	"08/28/2026,\"Online Banking transfer\",\"-1,000.00\",\"1,700.00\"\r\n"

func TestParseDownloadWithSummaryHeader(t *testing.T) {
	s, err := Parse(strings.NewReader(download))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Transactions) != 4 {
		t.Fatalf("got %d rows, want 4: %+v", len(s.Transactions), s.Transactions)
	}
	if got := s.Transactions[1].Description; got != "CHECKCARD 0802 COSTCO WHSE #1234 APEX, NC" {
		t.Errorf("quoted description = %q", got)
	}
	if got := s.Transactions[2].Amount; got != 2000 {
		t.Errorf("amount with thousands comma = %v, want 2000", got)
	}
	if s.BeginningBalance != 1234.56 || s.EndingBalance != 1700 {
		t.Errorf("balances = %v / %v, want 1234.56 / 1700", s.BeginningBalance, s.EndingBalance)
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse(strings.NewReader("foo,bar\n1,2\n")); err == nil {
		t.Error("expected error when header row is missing")
	}
	bad := "Date,Description,Amount,Running Bal.\n13/45/2026,OOPS,-1.00,2.00\n"
	if _, err := Parse(strings.NewReader(bad)); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("expected date error mentioning line 2, got %v", err)
	}
	badAmt := "Date,Description,Amount,Running Bal.\n08/01/2026,OOPS,abc,2.00\n"
	if _, err := Parse(strings.NewReader(badAmt)); err == nil {
		t.Error("expected amount error")
	}
}

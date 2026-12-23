package banktx

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func open(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func sum(s *Statement) float64 {
	total := 0.0
	for _, tx := range s.Transactions {
		total += tx.Amount
	}
	return total
}

func TestParseBofAChkCSV(t *testing.T) {
	s, err := Parse(SourceBofAChkCSV, open(t, "testdata/bofa-chk.month2.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Transactions) != 1 {
		t.Fatalf("got %d transactions, want 1 (balance row excluded)", len(s.Transactions))
	}
	tx := s.Transactions[0]
	if tx.Amount != -60 || tx.RunningBalance == nil || *tx.RunningBalance != 88.27 || tx.PostingDate.Format("2006-01-02") != "2018-02-20" {
		t.Errorf("unexpected transaction %+v", tx)
	}
	if !s.HasBeginningBalance || s.BeginningBalance != 148.27 || s.EndingBalance != 88.27 {
		t.Errorf("balances %v %v", s.BeginningBalance, s.EndingBalance)
	}
}

func TestParseBofACCCSV(t *testing.T) {
	s, err := Parse(SourceBofACCCSV, open(t, "testdata/bofa-cc.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Transactions) != 11 {
		t.Fatalf("got %d transactions, want 11", len(s.Transactions))
	}
	tx := s.Transactions[0]
	if tx.Source != SourceBofACCCSV || tx.Amount != -8.49 || tx.Address != "SAN RAMON     CA" || tx.ReferenceNumber == "" {
		t.Errorf("unexpected transaction %+v", tx)
	}
}

func TestParseTDTextSignedAmounts(t *testing.T) {
	s, err := Parse(SourceTDText, open(t, "testdata/td-sample.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Transactions) != 11 || s.Account != "123-4567890" {
		t.Fatalf("got %d transactions, account %q", len(s.Transactions), s.Account)
	}
	if s.Transactions[0].Amount != 418 || s.Transactions[4].Amount != -1000 {
		t.Errorf("signed amounts: deposit %v, payment %v", s.Transactions[0].Amount, s.Transactions[4].Amount)
	}
	if got := s.BeginningBalance + sum(s); got < s.EndingBalance-0.005 || got > s.EndingBalance+0.005 {
		t.Errorf("beginning + transactions = %.2f, ending %.2f", got, s.EndingBalance)
	}
	if s.Transactions[0].StatementPeriod != "2023-03-21/2023-04-20" {
		t.Errorf("period = %q", s.Transactions[0].StatementPeriod)
	}
}

func TestUnknownSource(t *testing.T) {
	_, err := Parse("wells", strings.NewReader(""))
	if !errors.Is(err, ErrUnknownSource) {
		t.Errorf("got %v, want ErrUnknownSource", err)
	}
	if Source("td").Valid() != true || Source("x").Valid() {
		t.Error("Valid() wrong")
	}
}

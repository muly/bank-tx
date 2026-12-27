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

func TestParseBofAChkText(t *testing.T) {
	s, err := Parse(SourceBofAChkText, open(t, "testdata/bofa-chk-sample.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Transactions) != 8 || s.Account != "4810 0000 1234" {
		t.Fatalf("got %d transactions, account %q", len(s.Transactions), s.Account)
	}
	if !s.HasBeginningBalance || s.BeginningBalance != 1250.00 || !s.HasEndingBalance || s.EndingBalance != 2116.75 {
		t.Errorf("balances = %.2f / %.2f", s.BeginningBalance, s.EndingBalance)
	}
	if got := s.BeginningBalance + sum(s); got < s.EndingBalance-0.005 || got > s.EndingBalance+0.005 {
		t.Errorf("beginning + transactions = %.2f, ending %.2f", got, s.EndingBalance)
	}
	if s.Transactions[0].Source != SourceBofAChkText || s.Transactions[0].Amount != 2500.00 || s.Transactions[0].StatementPeriod != "2026-01-15/2026-02-14" {
		t.Errorf("unexpected tx[0]: %+v", s.Transactions[0])
	}
	if s.Transactions[7].Section != "Service fees" || s.Transactions[7].Amount != -2.50 {
		t.Errorf("unexpected tx[7]: %+v", s.Transactions[7])
	}
}

func TestParseBofASavText(t *testing.T) {
	s, err := Parse(SourceBofASavText, open(t, "testdata/bofa-sav-sample.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Source != SourceBofASavText {
		t.Errorf("Source = %q, want %q", s.Source, SourceBofASavText)
	}
	if len(s.Transactions) != 4 || s.Account != "3250 0000 5678" {
		t.Fatalf("got %d transactions, account %q", len(s.Transactions), s.Account)
	}
	if !s.HasBeginningBalance || s.BeginningBalance != 1000.00 || !s.HasEndingBalance || s.EndingBalance != 1392.05 {
		t.Errorf("balances = %.2f / %.2f", s.BeginningBalance, s.EndingBalance)
	}
	if got := s.BeginningBalance + sum(s); got < s.EndingBalance-0.005 || got > s.EndingBalance+0.005 {
		t.Errorf("beginning + transactions = %.2f, ending %.2f", got, s.EndingBalance)
	}
	if s.Transactions[0].Source != SourceBofASavText || s.Transactions[0].Amount != 500.00 || s.Transactions[0].StatementPeriod != "2025-12-24/2026-01-21" {
		t.Errorf("unexpected tx[0]: %+v", s.Transactions[0])
	}
	if s.Transactions[1].Description != "Interest Earned" || s.Transactions[1].Amount != 0.05 || s.Transactions[1].Section != "Deposits and other additions" {
		t.Errorf("unexpected tx[1]: %+v", s.Transactions[1])
	}
	if s.Transactions[2].Section != "Other subtractions" || s.Transactions[2].Amount != -100.00 {
		t.Errorf("unexpected tx[2]: %+v", s.Transactions[2])
	}
	if s.Transactions[3].Section != "Service fees" || s.Transactions[3].Amount != -8.00 {
		t.Errorf("unexpected tx[3]: %+v", s.Transactions[3])
	}
}

func TestParseSynchronyCCText(t *testing.T) {
	s, err := Parse(SourceSynchronyCCText, open(t, "testdata/synchrony-cc-sample.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Source != SourceSynchronyCCText {
		t.Errorf("Source = %q, want %q", s.Source, SourceSynchronyCCText)
	}
	if len(s.Transactions) != 9 || s.Account != "XXXX-1234" {
		t.Fatalf("got %d transactions, account %q", len(s.Transactions), s.Account)
	}
	if !s.HasBeginningBalance || s.BeginningBalance != 10.00 || !s.HasEndingBalance || s.EndingBalance != -7.50 {
		t.Errorf("balances = %.2f / %.2f", s.BeginningBalance, s.EndingBalance)
	}
	// Normalized amounts are inverted from statement amounts: beginning - sum == ending.
	if got := s.BeginningBalance - sum(s); got < s.EndingBalance-0.005 || got > s.EndingBalance+0.005 {
		t.Errorf("beginning - normalized_sum = %.2f, ending %.2f", got, s.EndingBalance)
	}
	if s.Transactions[0].Amount != 50.00 || s.Transactions[0].Section != "Payments" || s.Transactions[0].StatementPeriod != "2026-11-14/2026-12-14" {
		t.Errorf("unexpected tx[0]: %+v", s.Transactions[0])
	}
	if s.Transactions[3].Amount != -15.00 || s.Transactions[3].Section != "Purchases and Other Debits" {
		t.Errorf("unexpected tx[3]: %+v", s.Transactions[3])
	}
	if s.Transactions[5].Amount != -6.00 || s.Transactions[5].Section != "Fees Charged" {
		t.Errorf("unexpected tx[5]: %+v", s.Transactions[5])
	}
}

package bofa_cc

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Ported from exp-api api/tx/bofa-cc_test.go and extended to check the
// converted fields (exp-api never implemented the transfer step).
func TestParseCSVSample(t *testing.T) {
	f, err := os.Open("../testdata/bofa-cc.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	txs, err := ParseCSV(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 11 {
		t.Fatalf("got %d transactions, want 11", len(txs))
	}
	first := txs[0]
	want := CSVTransaction{
		PostedDate:      time.Date(2018, 2, 21, 0, 0, 0, 0, time.UTC),
		ReferenceNumber: "24224438052104020357462",
		Payee:           "NOB HILL #629 SAN RAMON CA",
		Address:         "SAN RAMON     CA",
		Amount:          -8.49,
	}
	if first != want {
		t.Errorf("first row = %+v, want %+v", first, want)
	}
	last := txs[len(txs)-1]
	if last.Payee != "WHOLEFDS RAM 10126 SAN RAMON CA" || last.Amount != -48.38 {
		t.Errorf("last row = %+v", last)
	}
}

func TestParseCSVAlternateHeadersAndPayments(t *testing.T) {
	in := "PostedDate,ReferenceNumber,Payee,Address,Amount\n" +
		"03/02/2026,111,PAYMENT - THANK YOU,,1500.00\n" +
		"03/03/2026,222,\"SQ *COFFEE, SHOP\",\"RALEIGH NC\",\"(4.75)\"\n" +
		"\n"
	txs, err := ParseCSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 2 {
		t.Fatalf("got %d, want 2", len(txs))
	}
	if txs[0].Amount != 1500 {
		t.Errorf("payment amount = %v, want 1500", txs[0].Amount)
	}
	if txs[1].Payee != "SQ *COFFEE, SHOP" || txs[1].Amount != -4.75 {
		t.Errorf("row 2 = %+v", txs[1])
	}
}

func TestParseCSVErrors(t *testing.T) {
	if _, err := ParseCSV(strings.NewReader("a,b\n1,2\n")); err == nil {
		t.Error("expected missing header error")
	}
	if _, err := ParseCSV(strings.NewReader("Posted Date,Reference Number,Payee,Address,Amount\nnope,1,X,,1.00\n")); err == nil {
		t.Error("expected invalid date error")
	}
}

func TestParseStatementAnyYear(t *testing.T) {
	for _, year := range []string{"2023", "2024", "2025", "2026"} {
		in := "Account# 4400 1234 5678 1234\n" +
			"September 12 - October 11, " + year + "\n" +
			"Previous Balance $100.00\n" +
			"Payments and Other Credits $0.00\n" +
			"Purchases and Adjustments $25.00\n" +
			"Fees Charged $0.00\n" +
			"Interest Charged $0.00\n" +
			"New Balance Total $125.00\n" +
			"Purchases and Adjustments\n" +
			"09/20 09/21 COSTCO WHSE #1111 TOWN STATE 6299 1234 25.00\n" +
			"TOTAL PURCHASES AND ADJUSTMENTS FOR THIS PERIOD $25.00\n"
		s, err := ParseStatement(in)
		if err != nil {
			t.Fatalf("%s: %v", year, err)
		}
		if got := s.PeriodEndDate.Format("2006"); got != year {
			t.Errorf("period end year = %s, want %s", got, year)
		}
		if len(s.Transactions) != 1 || s.Transactions[0].PostingDate.Format("2006") != year {
			t.Errorf("%s: transactions = %+v", year, s.Transactions)
		}
	}
}

func TestParseStatementCrossYear(t *testing.T) {
	in := "Account# 4400 1234 5678 1234\n" +
		"December 12 - January 11, 2026\n" +
		"Previous Balance $0.00\n" +
		"Payments and Other Credits $0.00\n" +
		"Purchases and Adjustments $30.00\n" +
		"Fees Charged $0.00\n" +
		"Interest Charged $0.00\n" +
		"New Balance Total $30.00\n" +
		"Purchases and Adjustments\n" +
		"12/20 12/21 SHOP A 6299 1234 10.00\n" +
		"01/05 01/06 SHOP B 6299 1234 20.00\n"
	s, err := ParseStatement(in)
	if err != nil {
		t.Fatal(err)
	}
	if s.PeriodStartDate.Year() != 2025 {
		t.Errorf("period start = %v, want 2025", s.PeriodStartDate)
	}
	if y := s.Transactions[0].TransactionDate.Year(); y != 2025 {
		t.Errorf("December tx year = %d, want 2025", y)
	}
	if y := s.Transactions[1].TransactionDate.Year(); y != 2026 {
		t.Errorf("January tx year = %d, want 2026", y)
	}
}

func TestParseStatementReturnsBalanceErrors(t *testing.T) {
	in := "September 12 - October 11, 2026\nPrevious Balance not-a-number\n"
	if _, err := ParseStatement(in); err == nil || !strings.Contains(err.Error(), "beginBalance") {
		t.Errorf("expected beginBalance parse error, got %v", err)
	}
	if _, err := ParseStatement("no period here\n"); err == nil {
		t.Error("expected error when statement period is missing")
	}
}

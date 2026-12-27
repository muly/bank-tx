package bofa_chk

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseStatementSample(t *testing.T) {
	b, err := os.ReadFile("../testdata/bofa-chk-sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseStatement(string(b))
	if err != nil {
		t.Fatalf("ParseStatement: %v", err)
	}
	if s.AccountNumber != "4810 0000 1234" {
		t.Errorf("AccountNumber = %q, want %q", s.AccountNumber, "4810 0000 1234")
	}
	wantStart := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 2, 14, 0, 0, 0, 0, time.UTC)
	if !s.PeriodStartDate.Equal(wantStart) || !s.PeriodEndDate.Equal(wantEnd) {
		t.Errorf("period = %v..%v, want %v..%v", s.PeriodStartDate, s.PeriodEndDate, wantStart, wantEnd)
	}
	if !s.HasBeginningBalance || s.BeginningBalance != 1250.00 {
		t.Errorf("BeginningBalance = %v (has=%v), want 1250.00", s.BeginningBalance, s.HasBeginningBalance)
	}
	if !s.HasEndingBalance || s.EndingBalance != 2116.75 {
		t.Errorf("EndingBalance = %v (has=%v), want 2116.75", s.EndingBalance, s.HasEndingBalance)
	}
	if len(s.Transactions) != 8 {
		t.Fatalf("got %d transactions, want 8", len(s.Transactions))
	}

	// Verify multi-line deposit description joined cleanly.
	tx0 := s.Transactions[0]
	if tx0.Category != "Deposits and other additions" || tx0.Amount != 2500.00 ||
		!strings.Contains(tx0.Description, "ID:9876543210 PPD") {
		t.Errorf("tx[0] = %+v", tx0)
	}

	// Verify 3-line withdrawal description (including line starting with hyphen).
	tx4 := s.Transactions[4]
	if tx4.Category != "Withdrawals and other subtractions" || tx4.Amount != -1500.00 ||
		!strings.Contains(tx4.Description, "PMT INFO: 0201 RENT") ||
		!strings.Contains(tx4.Description, "-800-555-0199 0000") {
		t.Errorf("tx[4] = %+v", tx4)
	}

	// Verify transaction after "- continued" page break.
	tx5 := s.Transactions[5]
	if tx5.Category != "Withdrawals and other subtractions" || tx5.Amount != -75.00 ||
		tx5.Description != "Zelle Transfer Conf# abcd12345; Jordan Lee" {
		t.Errorf("tx[5] = %+v", tx5)
	}

	// Verify Check.
	tx6 := s.Transactions[6]
	if tx6.Category != "Checks" || tx6.Amount != -150.00 || tx6.Description != "Check #1042" {
		t.Errorf("tx[6] = %+v", tx6)
	}

	// Verify multi-line Service fee (and Note line not appended).
	tx7 := s.Transactions[7]
	if tx7.Category != "Service fees" || tx7.Amount != -2.50 ||
		!strings.HasSuffix(tx7.Description, "RALEIGH NC FEE") ||
		strings.Contains(tx7.Description, "Note your Ending Balance") {
		t.Errorf("tx[7] = %+v", tx7)
	}
}

func TestParseStatementSplitSubtractionsAndTwoColumnChecks(t *testing.T) {
	input := `
Your Advantage Plus Banking
for March 1, 2026 to March 31, 2026 Account number: 1111 2222 3333
Account summary
Beginning balance on March 1, 2026 $1,000.00
Deposits and other additions 500.00
ATM and debit card subtractions -40.00
Other subtractions -60.00
Checks -300.00
Service fees -0.00
Ending balance on March 31, 2026 $1,100.00
Deposits and other additions
Date Description Amount
03/05/26 DIRECT DEPOSIT 500.00
Total deposits and other additions $500.00
ATM and debit card subtractions
Date Description Amount
03/10/26 CHECKCARD 0309 COFFEE SHOP -40.00
Total ATM and debit card subtractions -$40.00
Other subtractions
Date Description Amount
03/15/26 ONLINE PAYMENT -60.00
Total other subtractions -$60.00
Checks
Date Check # Amount Date Check # Amount
03/20/26 2001 -100.00 03/25/26 2002* -200.00
Total checks -$300.00
`
	s, err := ParseStatement(input)
	if err != nil {
		t.Fatalf("ParseStatement: %v", err)
	}
	if len(s.Transactions) != 5 {
		t.Fatalf("got %d transactions, want 5: %+v", len(s.Transactions), s.Transactions)
	}
	if s.Transactions[1].Category != "ATM and debit card subtractions" || s.Transactions[1].Amount != -40 {
		t.Errorf("tx[1] = %+v", s.Transactions[1])
	}
	if s.Transactions[3].Description != "Check #2001" || s.Transactions[4].Description != "Check #2002" {
		t.Errorf("checks = %+v / %+v", s.Transactions[3], s.Transactions[4])
	}
}

func TestParseStatementErrors(t *testing.T) {
	if _, err := ParseStatement("not a bank statement"); err == nil {
		t.Error("expected error on non-statement input")
	}

	sectionMismatch := `
Account summary
Beginning balance on March 1, 2026 $100.00
Ending balance on March 31, 2026 $150.00
Deposits and other additions
Date Description Amount
03/05/26 DIRECT DEPOSIT 50.00
Total deposits and other additions $99.00
`
	if _, err := ParseStatement(sectionMismatch); err == nil || !strings.Contains(err.Error(), "total mismatch") {
		t.Errorf("expected section total mismatch error, got %v", err)
	}

	balanceMismatch := `
Account summary
Beginning balance on March 1, 2026 $100.00
Ending balance on March 31, 2026 $200.00
Deposits and other additions
Date Description Amount
03/05/26 DIRECT DEPOSIT 50.00
Total deposits and other additions $50.00
`
	if _, err := ParseStatement(balanceMismatch); err == nil || !strings.Contains(err.Error(), "balance reconciliation failed") {
		t.Errorf("expected balance reconciliation error, got %v", err)
	}
}

func TestParseDepositStatementSavingsSample(t *testing.T) {
	b, err := os.ReadFile("../testdata/bofa-sav-sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseDepositStatement("bofa_sav", string(b))
	if err != nil {
		t.Fatalf("ParseDepositStatement: %v", err)
	}
	if s.AccountNumber != "3250 0000 5678" {
		t.Errorf("AccountNumber = %q, want %q", s.AccountNumber, "3250 0000 5678")
	}
	if len(s.Transactions) != 4 {
		t.Fatalf("got %d transactions, want 4", len(s.Transactions))
	}
	if !s.HasBeginningBalance || s.BeginningBalance != 1000.00 || !s.HasEndingBalance || s.EndingBalance != 1392.05 {
		t.Errorf("balances = %.2f / %.2f", s.BeginningBalance, s.EndingBalance)
	}
	if _, err := ParseDepositStatement("bofa_sav", "not a statement"); err == nil || !strings.HasPrefix(err.Error(), "bofa_sav:") {
		t.Errorf("expected bofa_sav error prefix, got %v", err)
	}
}

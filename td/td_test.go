package td

import (
	"strings"
	"testing"
	"time"
)

const crossYear = `
Statement Period: Dec 21 2025-Jan 20 2026
TD Convenience Checking
Some Name
Account # 123-4567890

ACCOUNT SUMMARY
Beginning Balance 1,000.00
Deposits 500.00
Electronic Deposits 2,000.00
Electronic Payments 300.00
Debit Card Purchases 150.25
ATM Withdrawals 100.00
Checks Paid 250.00
Service Charges 15.00
Ending Balance 2,684.75

DAILY ACCOUNT ACTIVITY
Deposits
POSTING DATE DESCRIPTION AMOUNT
12/22 MOBILE DEPOSIT 500.00
Subtotal: 500.00
Electronic Deposits
POSTING DATE DESCRIPTION AMOUNT
01/05 ACH DEPOSIT, EMPLOYER PAYROLL 2,000.00
Subtotal: 2,000.00
Debit Card Purchases
POSTING DATE DESCRIPTION AMOUNT
12/24 DEBIT CARD PURCHASE, COSTCO WHSE 100.25
01/10 VISA DDA PUR, TARGET 50.00
Subtotal: 150.25
ATM Withdrawals
POSTING DATE DESCRIPTION AMOUNT
12/27 ATM WITHDRAWAL 100.00
Subtotal: 100.00
Checks Paid
POSTING DATE DESCRIPTION AMOUNT
01/08 CHECK 250.00
Subtotal: 250.00
Electronic Payments
POSTING DATE DESCRIPTION AMOUNT
01/12 TD BILL PAY SERV, BANK OF AMERICA ONLINE PMT 300.00
Subtotal: 300.00
Service Charges
POSTING DATE DESCRIPTION AMOUNT
01/20 MONTHLY MAINTENANCE FEE 15.00
Subtotal: 15.00
`

func TestParseStatementCrossYearAndSections(t *testing.T) {
	s, err := ParseStatement(crossYear)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Transactions) != 8 {
		t.Fatalf("got %d transactions, want 8: %+v", len(s.Transactions), s.Transactions)
	}
	want := []struct {
		category string
		date     string
		credit   bool
	}{
		{"Deposits", "2025-12-22", true},
		{"Electronic Deposits", "2026-01-05", true},
		{"Debit Card Purchases", "2025-12-24", false},
		{"Debit Card Purchases", "2026-01-10", false},
		{"ATM Withdrawals", "2025-12-27", false},
		{"Checks Paid", "2026-01-08", false},
		{"Electronic Payments", "2026-01-12", false},
		{"Service Charges", "2026-01-20", false},
	}
	for i, w := range want {
		got := s.Transactions[i]
		if got.Category != w.category || got.PostingDate.Format("2006-01-02") != w.date || got.IsCredit() != w.credit {
			t.Errorf("tx %d = {%s %s credit=%v}, want {%s %s credit=%v}", i,
				got.Category, got.PostingDate.Format("2006-01-02"), got.IsCredit(), w.category, w.date, w.credit)
		}
	}
	if !s.PeriodStartDate.Equal(time.Date(2025, 12, 21, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("period start = %v", s.PeriodStartDate)
	}
}

func TestParseStatementDetectsMissingSection(t *testing.T) {
	// Drop the ATM section heading: its transaction lands in the previous
	// section, so that section's subtotal no longer matches.
	in := strings.Replace(crossYear, "ATM Withdrawals\nPOSTING DATE DESCRIPTION AMOUNT\n", "", 1)
	if _, err := ParseStatement(in); err == nil {
		t.Error("expected a subtotal mismatch error")
	}
}

func TestParseStatementBalanceMismatch(t *testing.T) {
	in := strings.Replace(crossYear, "Ending Balance 2,684.75", "Ending Balance 2,000.00", 1)
	if _, err := ParseStatement(in); err == nil || !strings.Contains(err.Error(), "ending balance mismatch") {
		t.Errorf("expected ending balance mismatch, got %v", err)
	}
}

func TestParseStatementErrors(t *testing.T) {
	if _, err := ParseStatement("TD Convenience Checking\n"); err == nil {
		t.Error("expected error when statement period is missing")
	}
	in := strings.Replace(crossYear, "Statement Period: Dec 21 2025", "Statement Period: Dex 21 2025", 1)
	if _, err := ParseStatement(in); err == nil || !strings.Contains(err.Error(), "period start") {
		t.Errorf("expected period start error, got %v", err)
	}
}

func TestYearFor(t *testing.T) {
	start := time.Date(2025, 12, 21, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	if y := yearFor(time.December, start, end); y != 2025 {
		t.Errorf("December = %d, want 2025", y)
	}
	if y := yearFor(time.January, start, end); y != 2026 {
		t.Errorf("January = %d, want 2026", y)
	}
	same := time.Date(2023, 4, 20, 0, 0, 0, 0, time.UTC)
	if y := yearFor(time.March, time.Date(2023, 3, 21, 0, 0, 0, 0, time.UTC), same); y != 2023 {
		t.Errorf("same-year = %d, want 2023", y)
	}
}

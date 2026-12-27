package synchrony_cc

import (
	"math"
	"strings"
	"testing"
	"time"
)

const syntheticMultiPage = `JANE DOE
Account Number ending in 1234
PAGE 1 of 3 Visit us at mastercard.syf.com Customer Service: 1-800-555-0100
Account Summary
Previous Balance as of 11/14/2026 $10.00 Credit Limit $5,000
Payments - 50.00 Available Credit $5,000
Other Credits - 20.50 Cash Limit $1,000
Purchases/Debits + 45.00 Available Cash $1,000
Fees Charged + 8.00 Rewards Summary
New Balance as of 12/14/2026 - $7.50 2% Cash Back Earned This $0.50
31 Day Billing Cycle from 11/14/2026 to 12/14/2026 Period
Rewards Detail
2% Cash Back Earned This Period $0.50
Transaction Detail
Date Reference # Description Amount
Payments -$50.00
12/05 1111111A222B333C4 ONLINE PAYMENT THANK YOU -$50.00
Other Credits -$20.50
12/06 2222222D333E444F5 EXAMPLE STORE SEATTLE WA -$20.00
12/14 CASH BACK REWARDS -$0.50
Purchases and Other Debits $45.00
11/18 3333333G444H555J6 ACME CLOUD SERVICES SAN JOSE CA $15.00
11/22 4444444K555L666M7 SAMPLE MARKET AUSTIN TX $30.00
(Continued on next page)
Please do not pay, as of this Account Number xxxx xxxx xxxx 1234
JANE DOE
100 MAIN ST
ANYTOWN NC 27500-0001
JANE DOE
Account Number ending in 1234
PAGE 2 of 3 Visit us at mastercard.syf.com
Transaction Detail (Continued)
Date Reference # Description Amount
Total Fees Charged This Period $8.00
12/04 LATE FEE $6.00
12/14 MINIMUM INTEREST CHARGE $2.00
Total Interest Charged This Period $0.00
12/14 INTEREST CHARGE ON PURCHASES & $0.00
BALANCE TRANSFERS
12/14 INTEREST CHARGE ON CASH ADVANCES $0.00
2026 Year-to-Date Fees and Interest
Total Fees Charged $8.00
Total Interest Charged $0.00
Interest Charge Calculation
Purchases & Balance Transfers N/A 24.99% (v) $20.00 $0.40
`

func TestParseStatementMultiPage(t *testing.T) {
	s, err := ParseStatement(syntheticMultiPage)
	if err != nil {
		t.Fatalf("ParseStatement: %v", err)
	}
	if s.AccountNumber != "XXXX-1234" {
		t.Errorf("AccountNumber = %q, want XXXX-1234", s.AccountNumber)
	}
	wantStart := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	if !s.PeriodStartDate.Equal(wantStart) || !s.PeriodEndDate.Equal(wantEnd) {
		t.Errorf("period = %s..%s, want %s..%s", s.PeriodStartDate, s.PeriodEndDate, wantStart, wantEnd)
	}
	if s.BeginningBalance != 10.00 || s.EndingBalance != -7.50 {
		t.Errorf("balances = %.2f / %.2f, want 10.00 / -7.50", s.BeginningBalance, s.EndingBalance)
	}
	if len(s.Transactions) != 9 {
		t.Fatalf("got %d transactions, want 9", len(s.Transactions))
	}
	// Payment with reference number
	if s.Transactions[0].ReferenceNumber != "1111111A222B333C4" || s.Transactions[0].Description != "ONLINE PAYMENT THANK YOU" || s.Transactions[0].Amount != -50.00 || s.Transactions[0].Category != "Payments" {
		t.Errorf("tx[0] = %+v", s.Transactions[0])
	}
	// Other Credit without reference number
	if s.Transactions[2].ReferenceNumber != "" || s.Transactions[2].Description != "CASH BACK REWARDS" || s.Transactions[2].Amount != -0.50 || s.Transactions[2].Category != "Other Credits" {
		t.Errorf("tx[2] = %+v", s.Transactions[2])
	}
	// Multi-line interest description
	if s.Transactions[7].Description != "INTEREST CHARGE ON PURCHASES & BALANCE TRANSFERS" || s.Transactions[7].Amount != 0 || s.Transactions[7].Category != "Interest Charged" {
		t.Errorf("tx[7] = %+v", s.Transactions[7])
	}
}

func TestParseStatementYearRolloverAndSectionContinuation(t *testing.T) {
	text := `JANE DOE
Account Number 5400 1234 5678 9876
Account Summary
Previous Balance as of 12/15/2025 $100.00
Payments - 100.00
Purchases/Debits + 75.25
Interest Charged + 4.75
New Balance as of 01/14/2026 $80.00
31 Day Billing Cycle from 12/15/2025 to 01/14/2026
Transaction Detail
Date Reference # Description Amount
Payments -$100.00
12/28 9999999Z888Y777X6 AUTOPAY PAYMENT -$100.00
Purchases and Other Debits $75.25
12/20 5555555A111B222C3 WINTER STORE DENVER CO $25.00
(Continued on next page)
PAGE 2 of 2
Transaction Detail (Continued)
Date Reference # Description Amount
01/05 6666666D333E444F5 NEW YEAR SHOP BOSTON MA $50.25
Total Interest Charged This Period $4.75
01/14 INTEREST CHARGE ON PURCHASES $4.75
2026 Year-to-Date Fees and Interest
`
	s, err := ParseStatement(text)
	if err != nil {
		t.Fatalf("ParseStatement: %v", err)
	}
	// Full 16-digit PAN must be masked to last 4.
	if s.AccountNumber != "XXXX-9876" {
		t.Errorf("AccountNumber = %q, want XXXX-9876", s.AccountNumber)
	}
	if len(s.Transactions) != 4 {
		t.Fatalf("got %d transactions, want 4", len(s.Transactions))
	}
	if s.Transactions[0].Date != time.Date(2025, 12, 28, 0, 0, 0, 0, time.UTC) {
		t.Errorf("tx[0].Date = %s, want 2025-12-28", s.Transactions[0].Date)
	}
	if s.Transactions[1].Date != time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC) {
		t.Errorf("tx[1].Date = %s, want 2025-12-20", s.Transactions[1].Date)
	}
	// Section continued across page break.
	if s.Transactions[2].Date != time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC) || s.Transactions[2].Category != "Purchases and Other Debits" {
		t.Errorf("tx[2] = %+v", s.Transactions[2])
	}
	if math.Abs(s.Transactions[3].Amount-4.75) > 0.001 {
		t.Errorf("tx[3].Amount = %.2f, want 4.75", s.Transactions[3].Amount)
	}
}

func TestParseStatementOptionalEmptySections(t *testing.T) {
	text := `JANE DOE
Account Number ending in 4321
Account Summary
Previous Balance as of 03/01/2026 $0.00
Purchases/Debits + 25.00
New Balance as of 03/31/2026 $25.00
Transaction Detail
Date Reference # Description Amount
Purchases and Other Debits $25.00
03/10 7777777Q111W222E3 COFFEE SHOP RALEIGH NC $25.00
Interest Charge Calculation
`
	s, err := ParseStatement(text)
	if err != nil {
		t.Fatalf("ParseStatement: %v", err)
	}
	if len(s.Transactions) != 1 || s.EndingBalance != 25.00 {
		t.Errorf("unexpected statement: %+v", s)
	}
}

func TestParseStatementErrors(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		wantErr string
	}{
		{
			name:    "missing billing period",
			text:    "Account Summary\nPayments - 10.00\n",
			wantErr: "billing period",
		},
		{
			name: "summary mismatch by 1 cent",
			text: `Account Summary
Previous Balance as of 03/01/2026 $10.00
Purchases/Debits + 25.00
New Balance as of 03/31/2026 $35.01`,
			wantErr: "summary balance mismatch",
		},
		{
			name: "section total mismatch",
			text: `Account Summary
Previous Balance as of 03/01/2026 $0.00
Purchases/Debits + 25.00
New Balance as of 03/31/2026 $25.00
Transaction Detail
Date Reference # Description Amount
Purchases and Other Debits $25.00
03/10 7777777Q111W222E3 COFFEE SHOP $24.00`,
			wantErr: "total mismatch",
		},
		{
			name: "transaction balance mismatch",
			text: `Account Summary
Previous Balance as of 03/01/2026 $10.00
Purchases/Debits + 25.00
New Balance as of 03/31/2026 $35.00
Transaction Detail
Date Reference # Description Amount
Purchases and Other Debits $20.00
03/10 7777777Q111W222E3 COFFEE SHOP $20.00`,
			wantErr: "transaction balance mismatch",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseStatement(tc.text)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got err=%v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

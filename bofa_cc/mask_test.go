package bofa_cc

import "testing"

// TestAccountNumbersMasked checks that the statement account number and the
// per-transaction card digits are stored masked as XXXX-####.
func TestAccountNumbersMasked(t *testing.T) {
	in := "Account# 4400 1234 5678 9012\n" +
		"September 12 - October 11, 2026\n" +
		"Previous Balance $100.00\n" +
		"Payments and Other Credits $0.00\n" +
		"Purchases and Adjustments $25.00\n" +
		"Fees Charged $0.00\n" +
		"Interest Charged $0.00\n" +
		"New Balance Total $125.00\n" +
		"Purchases and Adjustments\n" +
		"09/20 09/21 COSTCO WHSE #1111 TOWN STATE 6299 9012 25.00\n" +
		"Interest Charged\n" +
		"10/11 10/11 INTEREST CHARGED ON PURCHASES 0.00\n" +
		"TOTAL PURCHASES AND ADJUSTMENTS FOR THIS PERIOD $25.00\n"
	s, err := ParseStatement(in)
	if err != nil {
		t.Fatal(err)
	}
	if s.AccountNumber != "XXXX-9012" {
		t.Errorf("statement AccountNumber = %q, want XXXX-9012", s.AccountNumber)
	}
	if len(s.Transactions) != 2 {
		t.Fatalf("got %d transactions, want 2", len(s.Transactions))
	}
	if s.Transactions[0].AccountNumber != "XXXX-9012" {
		t.Errorf("transaction AccountNumber = %q, want XXXX-9012", s.Transactions[0].AccountNumber)
	}
	// Interest lines carry no card digits and stay empty.
	if s.Transactions[1].AccountNumber != "" {
		t.Errorf("interest AccountNumber = %q, want empty", s.Transactions[1].AccountNumber)
	}

	// A statement without an account line keeps an empty account.
	s2, err := ParseStatement(in[len("Account# 4400 1234 5678 9012\n"):])
	if err != nil {
		t.Fatal(err)
	}
	if s2.AccountNumber != "" {
		t.Errorf("missing account = %q, want empty", s2.AccountNumber)
	}
}

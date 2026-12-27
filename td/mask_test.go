package td

import (
	"strings"
	"testing"
)

// TestAccountNumberMasked checks that the TD account number is stored masked
// as XXXX-#### rather than in full.
func TestAccountNumberMasked(t *testing.T) {
	s, err := ParseStatement(crossYear)
	if err != nil {
		t.Fatal(err)
	}
	if s.AccountNumber != "XXXX-7890" || strings.Contains(s.AccountNumber, "123-4567890") {
		t.Errorf("AccountNumber = %q, want XXXX-7890", s.AccountNumber)
	}

	// A statement without an account line keeps an empty account.
	s2, err := ParseStatement(strings.Replace(crossYear, "Account # 123-4567890\n", "", 1))
	if err != nil {
		t.Fatal(err)
	}
	if s2.AccountNumber != "" {
		t.Errorf("missing account = %q, want empty", s2.AccountNumber)
	}
}

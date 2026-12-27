package banktx

import (
	"regexp"
	"strings"
	"testing"
)

var reMaskedAccount = regexp.MustCompile(`^XXXX-[0-9]{1,4}$`)

// TestAccountsAreMaskedToLast4 checks that every source returns the account
// masked to its last 4 digits ("XXXX-1234") on the statement and on every
// transaction, and never the full account or card number.
func TestAccountsAreMaskedToLast4(t *testing.T) {
	bofaCC := "Account# 4400 1234 5678 9012\n" +
		"September 12 - October 11, 2026\n" +
		"Previous Balance $100.00\n" +
		"Payments and Other Credits $0.00\n" +
		"Purchases and Adjustments $25.00\n" +
		"Fees Charged $0.00\n" +
		"Interest Charged $0.00\n" +
		"New Balance Total $125.00\n" +
		"Purchases and Adjustments\n" +
		"09/20 09/21 COSTCO WHSE #1111 TOWN STATE 6299 9012 25.00\n" +
		"TOTAL PURCHASES AND ADJUSTMENTS FOR THIS PERIOD $25.00\n"

	cases := []struct {
		name   string
		source Source
		input  string // inline text, or empty to read file
		file   string
		want   string
		full   string // full account number printed on the statement, if any
	}{
		{name: "bofa_cc", source: SourceBofACCText, input: bofaCC, want: "XXXX-9012", full: "4400 1234 5678 9012"},
		{name: "bofa_chk", source: SourceBofAChkText, file: "testdata/bofa-chk-sample.txt", want: "XXXX-1234", full: "4810 0000 1234"},
		{name: "bofa_sav", source: SourceBofASavText, file: "testdata/bofa-sav-sample.txt", want: "XXXX-5678", full: "3250 0000 5678"},
		{name: "td", source: SourceTDText, file: "testdata/td-sample.txt", want: "XXXX-7890", full: "123-4567890"},
		{name: "synchrony_cc", source: SourceSynchronyCCText, file: "testdata/synchrony-cc-sample.txt", want: "XXXX-1234"},
		{name: "bofa_chk_csv", source: SourceBofAChkCSV, file: "testdata/bofa-chk.month2.csv", want: ""},
		{name: "bofa_cc_csv", source: SourceBofACCCSV, file: "testdata/bofa-cc.csv", want: ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var (
				s   *Statement
				err error
			)
			if c.file != "" {
				s, err = Parse(c.source, open(t, c.file))
			} else {
				s, err = Parse(c.source, strings.NewReader(c.input))
			}
			if err != nil {
				t.Fatal(err)
			}
			check := func(where, acct string) {
				if acct != c.want {
					t.Errorf("%s account = %q, want %q", where, acct, c.want)
				}
				if acct != "" && !reMaskedAccount.MatchString(acct) {
					t.Errorf("%s account %q is not masked as XXXX-####", where, acct)
				}
				if c.full != "" && strings.Contains(acct, c.full) {
					t.Errorf("%s account %q contains the full account number", where, acct)
				}
			}
			check("statement", s.Account)
			if len(s.Transactions) == 0 {
				t.Fatal("no transactions parsed")
			}
			for _, tx := range s.Transactions {
				check("transaction", tx.Account)
			}
		})
	}
}

package bofa_chk

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/muly/bank-tx/util"
)

// TextTransaction is one transaction parsed from a Bank of America checking
// monthly statement (plain text or layout-extracted PDF text).
//
// Amount is signed from the account's point of view: deposits and additions
// are positive, withdrawals, checks, and service fees are negative.
type TextTransaction struct {
	PostingDate time.Time
	Description string
	Amount      float64
	Category    string
}

// TextStatement is a parsed Bank of America checking monthly statement.
type TextStatement struct {
	AccountNumber       string
	PeriodStartDate     time.Time
	PeriodEndDate       time.Time
	BeginningBalance    float64
	EndingBalance       float64
	HasBeginningBalance bool
	HasEndingBalance    bool
	Transactions        []TextTransaction
}

type sectionDef struct {
	canonical string
	isDebit   bool
}

var textSections = map[string]sectionDef{
	"deposits and other additions":       {canonical: "Deposits and other additions", isDebit: false},
	"withdrawals and other subtractions": {canonical: "Withdrawals and other subtractions", isDebit: true},
	"atm and debit card subtractions":    {canonical: "ATM and debit card subtractions", isDebit: true},
	"other subtractions":                 {canonical: "Other subtractions", isDebit: true},
	"checks":                             {canonical: "Checks", isDebit: true},
	"service fees":                       {canonical: "Service fees", isDebit: true},
}

var (
	rePeriodLine = regexp.MustCompile("(?i)(?:for|!)\\s+([A-Za-z]+ \\d{1,2}, \\d{4})\\s+to\\s+([A-Za-z]+ \\d{1,2}, \\d{4})")
	reAccountNum = regexp.MustCompile("(?i)Account (?:number:|#)\\s*([\\d][\\d\\s-]*\\d)")
	reBegBalance = regexp.MustCompile("(?i)^Beginning balance on ([A-Za-z]+ \\d{1,2}, \\d{4})\\s+(-?\\$?-?[\\d,]+\\.\\d{2})$")
	reEndBalance = regexp.MustCompile("(?i)^Ending balance on ([A-Za-z]+ \\d{1,2}, \\d{4})\\s+(-?\\$?-?[\\d,]+\\.\\d{2})$")
	reSecTotal   = regexp.MustCompile("(?i)^Total (deposits and other additions|withdrawals and other subtractions|atm and debit card subtractions|other subtractions|checks|service fees)\\s+(-?\\$?-?[\\d,]+\\.\\d{2})$")
	reSecHeading = regexp.MustCompile("(?i)^(deposits and other additions|withdrawals and other subtractions|atm and debit card subtractions|other subtractions|checks|service fees)(?:\\s*-\\s*continued)?$")
	reTxLine     = regexp.MustCompile("^(\\d{2}/\\d{2}/\\d{2,4})\\s+(.+?)\\s+(-?\\$?-?[\\d,]+\\.\\d{2})$")
	reCheckEntry = regexp.MustCompile("(\\d{2}/\\d{2}/\\d{2,4})\\s+(\\d+\\*?)\\s+(-?\\$?-?[\\d,]+\\.\\d{2})")
	rePageFooter = regexp.MustCompile("(?i)(?:^|\\s)Page \\d+ of \\d+$")
)

func parseMoney(s string) (float64, error) {
	cleaned := strings.TrimSpace(s)
	cleaned = strings.ReplaceAll(cleaned, "$", "")
	cleaned = strings.ReplaceAll(cleaned, ",", "")
	return strconv.ParseFloat(cleaned, 64)
}

func parseShortDate(s string) (time.Time, error) {
	if len(s) == 10 {
		return time.Parse("01/02/2006", s)
	}
	return time.Parse("01/02/06", s)
}

func isColumnHeader(line string) bool {
	low := strings.ToLower(strings.Join(strings.Fields(line), " "))
	switch low {
	case "date description amount",
		"date transaction description amount",
		"date check # amount",
		"date check # bank reference amount",
		"date check # amount date check # amount":
		return true
	}
	return false
}

func isPageNoise(line string) bool {
	low := strings.ToLower(line)
	if rePageFooter.MatchString(line) {
		return true
	}
	if low == "continued on the next page" {
		return true
	}
	if strings.Contains(line, "! Account #") {
		return true
	}
	if strings.HasPrefix(low, "note your ending balance") {
		return true
	}
	if strings.HasPrefix(line, "©") && strings.Contains(low, "bank of america") {
		return true
	}
	if low == "this page intentionally left blank" {
		return true
	}
	return false
}

// ParseStatement parses plain text (or layout-extracted PDF text) of a Bank of
// America checking monthly statement and reconciles section totals and
// beginning/ending balances.
func ParseStatement(data string) (*TextStatement, error) {
	return ParseDepositStatement("bofa_chk", data)
}

// ParseDepositStatement parses plain text (or layout-extracted PDF text) of a
// Bank of America deposit account monthly statement (checking or savings) and
// reconciles section totals and beginning/ending balances. label prefixes any
// returned error (e.g. "bofa_chk" or "bofa_sav").
func ParseDepositStatement(label, data string) (*TextStatement, error) {
	var stmt TextStatement
	var currentSection string
	canContinue := false

	sectionTotals := map[string]float64{}
	sectionSums := map[string]float64{}

	lines := strings.Split(data, "\n")
	for idx, raw := range lines {
		lineNo := idx + 1
		line := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
		if line == "" {
			continue
		}

		// Extract statement period (first match wins).
		if stmt.PeriodStartDate.IsZero() {
			if m := rePeriodLine.FindStringSubmatch(line); m != nil {
				start, err1 := time.Parse("January 2, 2006", m[1])
				end, err2 := time.Parse("January 2, 2006", m[2])
				if err1 == nil && err2 == nil {
					stmt.PeriodStartDate = start
					stmt.PeriodEndDate = end
				}
			}
		}

		// Extract account number (first match wins).
		if stmt.AccountNumber == "" {
			if m := reAccountNum.FindStringSubmatch(line); m != nil {
				// Keep only the masked last 4 digits; never store the full number.
				stmt.AccountNumber = util.MaskAccount(m[1])
			}
		}

		// Account summary balances.
		if m := reBegBalance.FindStringSubmatch(line); m != nil {
			val, err := parseMoney(m[2])
			if err != nil {
				return nil, fmt.Errorf("%s: line %d: invalid beginning balance %q: %w", label, lineNo, m[2], err)
			}
			stmt.BeginningBalance = val
			stmt.HasBeginningBalance = true
			if stmt.PeriodStartDate.IsZero() {
				if d, err := time.Parse("January 2, 2006", m[1]); err == nil {
					stmt.PeriodStartDate = d
				}
			}
			continue
		}
		if m := reEndBalance.FindStringSubmatch(line); m != nil {
			val, err := parseMoney(m[2])
			if err != nil {
				return nil, fmt.Errorf("%s: line %d: invalid ending balance %q: %w", label, lineNo, m[2], err)
			}
			stmt.EndingBalance = val
			stmt.HasEndingBalance = true
			if stmt.PeriodEndDate.IsZero() {
				if d, err := time.Parse("January 2, 2006", m[1]); err == nil {
					stmt.PeriodEndDate = d
				}
			}
			continue
		}

		// Section total line ends the current section.
		if m := reSecTotal.FindStringSubmatch(line); m != nil {
			sec := textSections[strings.ToLower(m[1])]
			val, err := parseMoney(m[2])
			if err != nil {
				return nil, fmt.Errorf("%s: line %d: invalid total for %s %q: %w", label, lineNo, sec.canonical, m[2], err)
			}
			sectionTotals[sec.canonical] = val
			currentSection = ""
			canContinue = false
			continue
		}

		// Section heading (or "- continued" heading on a subsequent page).
		if m := reSecHeading.FindStringSubmatch(line); m != nil {
			sec := textSections[strings.ToLower(m[1])]
			currentSection = sec.canonical
			canContinue = false
			continue
		}

		if currentSection == "" {
			continue
		}

		// Skip column headers and page headers/footers inside a section.
		if isColumnHeader(line) || isPageNoise(line) {
			canContinue = false
			continue
		}

		// Checks section may have one or two check columns on a single line.
		if currentSection == "Checks" {
			matches := reCheckEntry.FindAllStringSubmatch(line, -1)
			if len(matches) > 0 {
				for _, m := range matches {
					dt, err := parseShortDate(m[1])
					if err != nil {
						return nil, fmt.Errorf("%s: line %d: invalid check date %q: %w", label, lineNo, m[1], err)
					}
					amt, err := parseMoney(m[3])
					if err != nil {
						return nil, fmt.Errorf("%s: line %d: invalid check amount %q: %w", label, lineNo, m[3], err)
					}
					if amt > 0 {
						amt = -amt
					}
					chkNum := strings.TrimSuffix(m[2], "*")
					stmt.Transactions = append(stmt.Transactions, TextTransaction{
						PostingDate: dt,
						Description: "Check #" + chkNum,
						Amount:      amt,
						Category:    currentSection,
					})
					sectionSums[currentSection] += amt
				}
				canContinue = false
				continue
			}
		}

		// Standard transaction line: MM/DD/YY <description> <amount>
		if m := reTxLine.FindStringSubmatch(line); m != nil {
			dt, err := parseShortDate(m[1])
			if err != nil {
				return nil, fmt.Errorf("%s: line %d: invalid transaction date %q: %w", label, lineNo, m[1], err)
			}
			amt, err := parseMoney(m[3])
			if err != nil {
				return nil, fmt.Errorf("%s: line %d: invalid transaction amount %q: %w", label, lineNo, m[3], err)
			}
			stmt.Transactions = append(stmt.Transactions, TextTransaction{
				PostingDate: dt,
				Description: strings.TrimSpace(m[2]),
				Amount:      amt,
				Category:    currentSection,
			})
			sectionSums[currentSection] += amt
			canContinue = true
			continue
		}

		// Multi-line description continuation for the previous transaction.
		if canContinue && len(stmt.Transactions) > 0 {
			stmt.Transactions[len(stmt.Transactions)-1].Description += " " + line
		}
	}

	if !stmt.HasBeginningBalance && !stmt.HasEndingBalance && len(stmt.Transactions) == 0 {
		return nil, fmt.Errorf("%s: no Bank of America deposit statement data found", label)
	}

	// Reconcile each section against its printed Total line.
	for sec, printed := range sectionTotals {
		got := util.RoundToTwoDecimal(sectionSums[sec])
		want := util.RoundToTwoDecimal(printed)
		if math.Abs(got-want) > 0.005 {
			return nil, fmt.Errorf("%s: %s total mismatch: parsed %.2f, statement total %.2f", label, sec, got, want)
		}
	}

	// Reconcile beginning balance + all transactions == ending balance.
	if stmt.HasBeginningBalance && stmt.HasEndingBalance {
		totalTx := 0.0
		for _, tx := range stmt.Transactions {
			totalTx += tx.Amount
		}
		computed := util.RoundToTwoDecimal(stmt.BeginningBalance + totalTx)
		ending := util.RoundToTwoDecimal(stmt.EndingBalance)
		if math.Abs(computed-ending) > 0.005 {
			return nil, fmt.Errorf("%s: balance reconciliation failed: beginning %.2f + transactions %.2f = %.2f, expected ending %.2f",
				label, stmt.BeginningBalance, util.RoundToTwoDecimal(totalTx), computed, ending)
		}
	}

	return &stmt, nil
}

// Package synchrony_cc parses Synchrony Bank credit card monthly statements
// extracted as plain text (from pdftotext -layout or a layout-preserving PDF
// text extractor).
package synchrony_cc

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/muly/bank-tx/util"
)

// Transaction is a single row parsed from the Transaction Detail section of a
// Synchrony credit card statement. Amount uses the statement's own sign
// convention: purchases, fees, and interest are positive; payments and credits
// are negative.
type Transaction struct {
	Date            time.Time
	ReferenceNumber string
	Description     string
	Amount          float64
	Category        string
}

// Statement is a parsed Synchrony credit card monthly statement.
type Statement struct {
	AccountNumber    string
	PeriodStartDate  time.Time
	PeriodEndDate    time.Time
	BeginningBalance float64
	EndingBalance    float64
	Transactions     []Transaction
}

const centTolerance = 0.005

var (
	// Matches money amounts formatted as "$10.00", "- $7.50", "-$7.50",
	// "- 50.00", "+ 45.00", "$1,234.56", "0.00", etc.
	moneyPattern = `([+-])?\s*\$?\s*([+-])?\s*([\d,]+\.\d{2})`

	reAccountEnding = regexp.MustCompile(`(?i)Account Number ending in\s+(\d{4})\b`)
	reAccountMasked = regexp.MustCompile(`(?i)Account Number\s+(?:(?:[xX*]{4}[\s-]?){3}|(?:\d{4}[\s-]?){3})(\d{4})\b`)

	reBillingCycle = regexp.MustCompile(`(?i)Billing Cycle from\s+(\d{2}/\d{2}/\d{4})\s+to\s+(\d{2}/\d{2}/\d{4})`)

	rePrevBalance = regexp.MustCompile(`^Previous Balance as of\s+(\d{2}/\d{2}/\d{4})\s+` + moneyPattern)
	reNewBalance  = regexp.MustCompile(`^New Balance as of\s+(\d{2}/\d{2}/\d{4})\s+` + moneyPattern)

	reSummaryLine = []struct {
		name string
		re   *regexp.Regexp
	}{
		{"Payments", regexp.MustCompile(`^Payments\s+` + moneyPattern)},
		{"Other Credits", regexp.MustCompile(`^Other Credits\s+` + moneyPattern)},
		{"Purchases/Debits", regexp.MustCompile(`^Purchases(?:/Debits)?\s+` + moneyPattern)},
		{"Cash Advances", regexp.MustCompile(`^Cash Advances\s+` + moneyPattern)},
		{"Balance Transfers", regexp.MustCompile(`^Balance Transfers\s+` + moneyPattern)},
		{"Fees Charged", regexp.MustCompile(`^Fees Charged\s+` + moneyPattern)},
		{"Interest Charged", regexp.MustCompile(`^Interest Charged\s+` + moneyPattern)},
	}

	reTxDetailStart    = regexp.MustCompile(`(?i)^Transaction Detail$`)
	reTxDetailContinue = regexp.MustCompile(`(?i)^Transaction Detail\s*\(Continued\)$`)
	reContinuedNext    = regexp.MustCompile(`(?i)^\(Continued on next page\)$`)
	reTxColumnHeader   = regexp.MustCompile(`(?i)^Date\s+Reference\s*#\s+Description\s+Amount$`)
	reTxDetailEnd      = regexp.MustCompile(`(?i)^(?:\d{4}\s+Year-to-Date Fees and Interest|Interest Charge Calculation|Cardholder News and Information)\b`)

	reSectionHeaders = []struct {
		category string
		re       *regexp.Regexp
	}{
		{"Payments", regexp.MustCompile(`^Payments\s+` + moneyPattern + `$`)},
		{"Other Credits", regexp.MustCompile(`^Other Credits\s+` + moneyPattern + `$`)},
		{"Purchases and Other Debits", regexp.MustCompile(`^Purchases and Other Debits\s+` + moneyPattern + `$`)},
		{"Cash Advances", regexp.MustCompile(`^Cash Advances\s+` + moneyPattern + `$`)},
		{"Balance Transfers", regexp.MustCompile(`^Balance Transfers\s+` + moneyPattern + `$`)},
		{"Fees Charged", regexp.MustCompile(`^Total Fees Charged This Period\s+` + moneyPattern + `$`)},
		{"Interest Charged", regexp.MustCompile(`^Total Interest Charged This Period\s+` + moneyPattern + `$`)},
	}

	reTxRow    = regexp.MustCompile(`^(\d{2}/\d{2})\s+(.+?)\s+` + moneyPattern + `$`)
	reRefNum   = regexp.MustCompile(`^[A-Z0-9]{10,}$`)
	reHasDigit = regexp.MustCompile(`[0-9]`)
)

// ParseStatement parses Synchrony Bank credit card statement text and verifies
// summary totals, per-section totals, and transaction-to-balance math to the
// cent.
func ParseStatement(text string) (*Statement, error) {
	rawLines := strings.Split(text, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		l := strings.Join(strings.Fields(raw), " ")
		if l != "" {
			lines = append(lines, l)
		}
	}

	stmt := &Statement{}

	var (
		hasBegin, hasEnd  bool
		prevDate, newDate time.Time
		inSummary         bool
		summaryDelta      float64
		summarySeen       = make(map[string]bool)

		inTxDetail      bool
		txPaused        bool
		txEnded         bool
		currentSection  string
		canContinueDesc bool

		sectionExpected = make(map[string]float64)
		sectionOrder    []string
	)

	// First pass: header metadata, billing period, and account summary.
	for _, line := range lines {
		if stmt.AccountNumber == "" {
			if m := reAccountEnding.FindStringSubmatch(line); m != nil {
				stmt.AccountNumber = util.MaskAccount(m[1])
			} else if m := reAccountMasked.FindStringSubmatch(line); m != nil {
				stmt.AccountNumber = util.MaskAccount(m[1])
			}
		}

		if stmt.PeriodStartDate.IsZero() {
			if m := reBillingCycle.FindStringSubmatch(line); m != nil {
				start, err1 := time.Parse("01/02/2006", m[1])
				end, err2 := time.Parse("01/02/2006", m[2])
				if err1 != nil || err2 != nil {
					return nil, fmt.Errorf("synchrony_cc: invalid billing cycle dates %q to %q", m[1], m[2])
				}
				stmt.PeriodStartDate = start
				stmt.PeriodEndDate = end
			}
		}

		if line == "Account Summary" {
			inSummary = true
			continue
		}
		if inSummary {
			if line == "Rewards Detail" || reTxDetailStart.MatchString(line) {
				inSummary = false
				continue
			}
			if !hasBegin {
				if m := rePrevBalance.FindStringSubmatch(line); m != nil {
					d, err := time.Parse("01/02/2006", m[1])
					if err != nil {
						return nil, fmt.Errorf("synchrony_cc: invalid previous balance date %q: %w", m[1], err)
					}
					v, err := parseMoney(m[2], m[3], m[4])
					if err != nil {
						return nil, fmt.Errorf("synchrony_cc: invalid previous balance: %w", err)
					}
					prevDate = d
					stmt.BeginningBalance = v
					hasBegin = true
					continue
				}
			}
			if !hasEnd {
				if m := reNewBalance.FindStringSubmatch(line); m != nil {
					d, err := time.Parse("01/02/2006", m[1])
					if err != nil {
						return nil, fmt.Errorf("synchrony_cc: invalid new balance date %q: %w", m[1], err)
					}
					v, err := parseMoney(m[2], m[3], m[4])
					if err != nil {
						return nil, fmt.Errorf("synchrony_cc: invalid new balance: %w", err)
					}
					newDate = d
					stmt.EndingBalance = v
					hasEnd = true
					continue
				}
			}
			for _, s := range reSummaryLine {
				if summarySeen[s.name] {
					continue
				}
				if m := s.re.FindStringSubmatch(line); m != nil {
					v, err := parseMoney(m[1], m[2], m[3])
					if err != nil {
						return nil, fmt.Errorf("synchrony_cc: invalid summary %s: %w", s.name, err)
					}
					summaryDelta += v
					summarySeen[s.name] = true
					break
				}
			}
		}
	}

	// Fallback billing period from Previous/New Balance dates if Billing Cycle
	// line was absent.
	if stmt.PeriodStartDate.IsZero() && !prevDate.IsZero() {
		stmt.PeriodStartDate = prevDate
	}
	if stmt.PeriodEndDate.IsZero() && !newDate.IsZero() {
		stmt.PeriodEndDate = newDate
	}

	if stmt.PeriodStartDate.IsZero() || stmt.PeriodEndDate.IsZero() {
		return nil, errors.New("synchrony_cc: statement billing period not found")
	}
	if stmt.PeriodEndDate.Before(stmt.PeriodStartDate) {
		return nil, fmt.Errorf("synchrony_cc: billing period end %s before start %s",
			stmt.PeriodEndDate.Format("2006-01-02"), stmt.PeriodStartDate.Format("2006-01-02"))
	}
	if !hasBegin || !hasEnd {
		return nil, errors.New("synchrony_cc: account summary balances not found")
	}

	// Check 1: Summary balance math.
	summaryCalc := stmt.BeginningBalance + summaryDelta
	if math.Abs(summaryCalc-stmt.EndingBalance) > centTolerance {
		return nil, fmt.Errorf("synchrony_cc: summary balance mismatch: %.2f + %.2f = %.2f, want %.2f",
			stmt.BeginningBalance, summaryDelta, summaryCalc, stmt.EndingBalance)
	}

	// Second pass: Transaction Detail.
	for _, line := range lines {
		if txEnded {
			break
		}
		if !inTxDetail {
			if reTxDetailStart.MatchString(line) {
				inTxDetail = true
				txPaused = false
			}
			continue
		}
		if txPaused {
			if reTxDetailContinue.MatchString(line) {
				txPaused = false
				canContinueDesc = false
			}
			continue
		}
		if reContinuedNext.MatchString(line) {
			txPaused = true
			canContinueDesc = false
			continue
		}
		if reTxDetailEnd.MatchString(line) {
			txEnded = true
			canContinueDesc = false
			break
		}
		if reTxColumnHeader.MatchString(line) {
			continue
		}

		// Section header?
		matchedSection := false
		for _, sh := range reSectionHeaders {
			if m := sh.re.FindStringSubmatch(line); m != nil {
				total, err := parseMoney(m[1], m[2], m[3])
				if err != nil {
					return nil, fmt.Errorf("synchrony_cc: invalid section total for %s: %w", sh.category, err)
				}
				currentSection = sh.category
				if _, exists := sectionExpected[sh.category]; !exists {
					sectionOrder = append(sectionOrder, sh.category)
				}
				sectionExpected[sh.category] = total
				canContinueDesc = false
				matchedSection = true
				break
			}
		}
		if matchedSection {
			continue
		}

		if currentSection == "" {
			continue
		}

		// Transaction row?
		if m := reTxRow.FindStringSubmatch(line); m != nil {
			txDate, err := resolveDate(m[1], stmt.PeriodStartDate, stmt.PeriodEndDate)
			if err != nil {
				return nil, fmt.Errorf("synchrony_cc: invalid transaction date %q: %w", m[1], err)
			}
			ref, desc := splitRefAndDesc(m[2])
			amt, err := parseMoney(m[3], m[4], m[5])
			if err != nil {
				return nil, fmt.Errorf("synchrony_cc: invalid transaction amount on %q: %w", line, err)
			}
			stmt.Transactions = append(stmt.Transactions, Transaction{
				Date:            txDate,
				ReferenceNumber: ref,
				Description:     desc,
				Amount:          amt,
				Category:        currentSection,
			})
			canContinueDesc = true
			continue
		}

		// Continuation line for the previous transaction's description.
		if canContinueDesc && len(stmt.Transactions) > 0 {
			last := &stmt.Transactions[len(stmt.Transactions)-1]
			last.Description = strings.TrimSpace(last.Description + " " + line)
		}
	}

	// Check 2: Per-section totals.
	sectionActual := make(map[string]float64, len(sectionOrder))
	var txSum float64
	for _, tx := range stmt.Transactions {
		sectionActual[tx.Category] += tx.Amount
		txSum += tx.Amount
	}
	for _, cat := range sectionOrder {
		want := sectionExpected[cat]
		got := sectionActual[cat]
		if math.Abs(got-want) > centTolerance {
			return nil, fmt.Errorf("synchrony_cc: section %q total mismatch: parsed %.2f, statement says %.2f",
				cat, got, want)
		}
	}

	// Check 3: Overall balance reconciliation.
	txCalc := stmt.BeginningBalance + txSum
	if math.Abs(txCalc-stmt.EndingBalance) > centTolerance {
		return nil, fmt.Errorf("synchrony_cc: transaction balance mismatch: %.2f + %.2f = %.2f, want %.2f",
			stmt.BeginningBalance, txSum, txCalc, stmt.EndingBalance)
	}

	return stmt, nil
}

func parseMoney(signBefore, signAfter, num string) (float64, error) {
	cleaned := strings.ReplaceAll(num, ",", "")
	v, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, err
	}
	if signBefore == "-" || signAfter == "-" {
		v = -v
	}
	if v == 0 {
		v = 0
	}
	return v, nil
}

func splitRefAndDesc(body string) (ref, desc string) {
	body = strings.TrimSpace(body)
	idx := strings.IndexByte(body, ' ')
	if idx <= 0 {
		return "", body
	}
	first := body[:idx]
	rest := strings.TrimSpace(body[idx+1:])
	if rest != "" && reRefNum.MatchString(first) && reHasDigit.MatchString(first) {
		return first, rest
	}
	return "", body
}

func resolveDate(mmdd string, start, end time.Time) (time.Time, error) {
	parts := strings.Split(mmdd, "/")
	if len(parts) != 2 {
		return time.Time{}, fmt.Errorf("expected MM/DD, got %q", mmdd)
	}
	m, err1 := strconv.Atoi(parts[0])
	d, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || m < 1 || m > 12 || d < 1 || d > 31 {
		return time.Time{}, fmt.Errorf("invalid month/day %q", mmdd)
	}
	year := end.Year()
	if start.Year() != end.Year() && time.Month(m) > end.Month() {
		year = start.Year()
	}
	t := time.Date(year, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Month() != time.Month(m) || t.Day() != d {
		return time.Time{}, fmt.Errorf("nonexistent calendar date %s/%d", mmdd, year)
	}
	return t, nil
}

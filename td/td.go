// package td provides the parsing functions to process the td bank checking account statements
// TODO: need to verify if this code can process savings account statements aswell
package td

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/muly/bank-tx/util"
)

// Transaction struct to hold transaction data
type Transaction struct {
	Category    string
	PostingDate time.Time
	Description string
	// Amount is the amount as printed on the statement (always non-negative).
	// Use the category (or IsCredit) to tell deposits from withdrawals.
	Amount float64
}

// IsCredit reports whether the transaction belongs to a deposit/credit section.
func (t Transaction) IsCredit() bool {
	return sectionKind(t.Category) == credit
}

// Statement struct to hold overall statement info
type Statement struct {
	AccountNumber    string
	PeriodStartDate  time.Time
	PeriodEndDate    time.Time
	BeginningBalance float64
	EndingBalance    float64
	Transactions     []Transaction
}

type kind int

const (
	unknown kind = iota
	credit
	debit
)

// sectionNames maps known TD "DAILY ACCOUNT ACTIVITY" section headings
// (lower-cased) to whether they add to or subtract from the balance.
var sectionNames = map[string]kind{
	"deposits":                    credit,
	"electronic deposits":         credit,
	"other credits":               credit,
	"other deposits":              credit,
	"interest":                    credit,
	"interest paid":               credit,
	"electronic payments":         debit,
	"electronic withdrawals":      debit,
	"other withdrawals":           debit,
	"withdrawals":                 debit,
	"debit card purchases":        debit,
	"atm withdrawals":             debit,
	"atm/debit card transactions": debit,
	"checks paid":                 debit,
	"checks":                      debit,
	"service charges":             debit,
	"service charge":              debit,
	"fees":                        debit,
}

func sectionKind(name string) kind {
	return sectionNames[strings.ToLower(strings.Join(strings.Fields(name), " "))]
}

// Regular expressions to capture different data fields
var (
	rePeriod      = regexp.MustCompile(`Statement Period:\s*(\w+ \d{1,2} \d{4})\s*-\s*(\w+ \d{1,2} \d{4})`)
	reAccount     = regexp.MustCompile(`Account #\s*(\d{14}|\d{3}-\d{7})`)
	reBalance     = regexp.MustCompile(`^(Beginning|Ending) Balance\s+(-?[\d,]+\.\d{2})`)
	reTransaction = regexp.MustCompile(`^(\d{2}/\d{2})\s+(.+?)\s+(-?[\d,]+\.\d{2})$`)
	reSubtotal    = regexp.MustCompile(`^Subtotal:\s*([\d,]+\.\d{2})$`)
	reDailyHeader = regexp.MustCompile(`^DAILY (ACCOUNT )?ACTIVITY`)
	// a heading is a short line of words without digits
	reHeading = regexp.MustCompile(`^[A-Za-z][A-Za-z /&'-]*$`)
)

// ParseStatement parses the input data into a Statement struct
func ParseStatement(data string) (*Statement, error) {
	var statement Statement
	var currentCategory string
	inActivity := false

	lines := strings.Split(data, "\n")

	for n, raw := range lines {
		lineNo := n + 1
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}

		// Parse statement period for dates and year
		if match := rePeriod.FindStringSubmatch(line); match != nil {
			startDate, err := time.Parse("Jan 02 2006", match[1])
			if err != nil {
				return nil, fmt.Errorf("td: line %d: invalid statement period start %q: %w", lineNo, match[1], err)
			}
			endDate, err := time.Parse("Jan 02 2006", match[2])
			if err != nil {
				return nil, fmt.Errorf("td: line %d: invalid statement period end %q: %w", lineNo, match[2], err)
			}
			statement.PeriodStartDate = startDate
			statement.PeriodEndDate = endDate
			continue
		}

		// Parse account number
		if match := reAccount.FindStringSubmatch(line); match != nil {
			// Keep only the masked last 4 digits; never store the full number.
			statement.AccountNumber = util.MaskAccount(match[1])
			continue
		}

		// Parse beginning and ending balances
		if match := reBalance.FindStringSubmatch(line); match != nil {
			balance, err := strconv.ParseFloat(strings.ReplaceAll(match[2], ",", ""), 64)
			if err != nil {
				return nil, fmt.Errorf("td: line %d: invalid %s balance %q: %w", lineNo, strings.ToLower(match[1]), match[2], err)
			}
			if match[1] == "Beginning" {
				statement.BeginningBalance = balance
			} else {
				statement.EndingBalance = balance
			}
			continue
		}

		if reDailyHeader.MatchString(line) {
			inActivity = true
			continue
		}

		// Parse transaction categories. Known headings are always recognised;
		// once inside DAILY ACCOUNT ACTIVITY any other word-only heading is
		// treated as a section too (its credit/debit kind is then inferred
		// from the transactions when possible).
		if _, known := sectionNames[strings.ToLower(strings.Join(strings.Fields(line), " "))]; known ||
			(inActivity && reHeading.MatchString(line) && !isColumnHeader(line)) {
			currentCategory = line
			continue
		}

		// Parse transaction lines
		if match := reTransaction.FindStringSubmatch(line); match != nil {
			if currentCategory == "" {
				return nil, fmt.Errorf("td: line %d: transaction %q found before any activity section heading", lineNo, line)
			}
			postingDate, err := time.Parse("01/02", match[1])
			if err != nil {
				return nil, fmt.Errorf("td: line %d: invalid posting date %q: %w", lineNo, match[1], err)
			}
			postingDate = postingDate.AddDate(yearFor(postingDate.Month(), statement.PeriodStartDate, statement.PeriodEndDate)-postingDate.Year(), 0, 0)

			amount, err := strconv.ParseFloat(strings.ReplaceAll(match[3], ",", ""), 64)
			if err != nil {
				return nil, fmt.Errorf("td: line %d: invalid amount %q: %w", lineNo, match[3], err)
			}

			statement.Transactions = append(statement.Transactions, Transaction{
				Category:    currentCategory,
				PostingDate: postingDate,
				Description: match[2],
				Amount:      amount,
			})
			continue
		}

		// Parse sub-totals for validation
		if match := reSubtotal.FindStringSubmatch(line); match != nil {
			subtotal, err := strconv.ParseFloat(strings.ReplaceAll(match[1], ",", ""), 64)
			if err != nil {
				return nil, fmt.Errorf("td: line %d: invalid subtotal %q: %w", lineNo, match[1], err)
			}
			totalAmount := 0.0
			for _, transaction := range statement.Transactions {
				if transaction.Category == currentCategory {
					totalAmount += transaction.Amount
				}
			}
			if util.RoundToTwoDecimal(totalAmount) != util.RoundToTwoDecimal(subtotal) {
				return nil, fmt.Errorf("subtotal mismatch in category %s: expected %.2f, got %.2f", currentCategory, subtotal, totalAmount)
			}
			continue
		}
	}

	if statement.PeriodStartDate.IsZero() {
		return nil, fmt.Errorf("td: statement period not found")
	}

	// Final validation for beginning and ending balances
	net := 0.0
	for _, transaction := range statement.Transactions {
		switch sectionKind(transaction.Category) {
		case credit:
			net += transaction.Amount
		case debit:
			net -= transaction.Amount
		default:
			// Unknown section: infer from the sign. Statement amounts are
			// normally unsigned, so an unsigned amount in an unknown section
			// is treated as a withdrawal unless the description says deposit.
			if transaction.Amount < 0 || !looksLikeDeposit(transaction.Description) {
				net -= abs(transaction.Amount)
			} else {
				net += transaction.Amount
			}
		}
	}
	calculatedEndingBalance := util.RoundToTwoDecimal(statement.BeginningBalance + net)
	statement.EndingBalance = util.RoundToTwoDecimal(statement.EndingBalance)

	if calculatedEndingBalance != statement.EndingBalance {
		return nil, fmt.Errorf("ending balance mismatch: expected %.2f, got %.2f", statement.EndingBalance, calculatedEndingBalance)
	}

	return &statement, nil
}

func isColumnHeader(line string) bool {
	u := strings.ToUpper(line)
	return strings.HasPrefix(u, "POSTING DATE") || strings.HasPrefix(u, "DATE ")
}

func looksLikeDeposit(desc string) bool {
	u := strings.ToUpper(desc)
	return strings.Contains(u, "DEPOSIT") || strings.Contains(u, "CREDIT")
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// yearFor returns the year a MM/DD posting date belongs to. Statement lines
// carry no year, so on a statement that crosses a year boundary (for example
// Dec 21 2025 - Jan 20 2026) December dates take the start year and January
// dates take the end year.
func yearFor(month time.Month, start, end time.Time) int {
	if start.IsZero() {
		return 0
	}
	if start.Year() == end.Year() {
		return start.Year()
	}
	if month >= start.Month() {
		return start.Year()
	}
	return end.Year()
}

// WriteCSV writes the statement's transactions as CSV to w.
func WriteCSV(w io.Writer, statement *Statement) error {
	writer := csv.NewWriter(w)
	if err := writer.Write([]string{"Category", "Posting Date", "Description", "Amount"}); err != nil {
		return err
	}
	for _, t := range statement.Transactions {
		if err := writer.Write([]string{
			t.Category,
			t.PostingDate.Format("01/02/2006"),
			t.Description,
			fmt.Sprintf("%.2f", t.Amount),
		}); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

// SaveTransactionsToCSV saves the transactions to a CSV file named after the
// account number and statement period.
func SaveTransactionsToCSV(statement *Statement) error {
	filename := fmt.Sprintf("%s|%s_to_%s.csv", statement.AccountNumber,
		statement.PeriodStartDate.Format("Jan_02_2006"),
		statement.PeriodEndDate.Format("Jan_02_2006"))

	file, err := os.Create(filename)
	if err != nil {
		return err
	}
	defer file.Close()

	return WriteCSV(file, statement)
}

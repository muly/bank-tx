// Package csvutil holds small CSV helpers shared by the CSV parsers.
package csvutil

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Record is one CSV record together with the 1-based line number it starts on.
type Record struct {
	Line   int
	Fields []string
}

// ReadAll reads every record from r. Records may have different field counts,
// a leading UTF-8 BOM is dropped, and blank lines are kept out of the result.
func ReadAll(r io.Reader) ([]Record, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	var records []Record
	for {
		fields, err := cr.Read()
		if err == io.EOF {
			return records, nil
		}
		if err != nil {
			return nil, err
		}
		line, _ := cr.FieldPos(0)
		records = append(records, Record{Line: line, Fields: fields})
	}
}

// NormalizeHeader lower-cases a header cell and removes spaces, underscores,
// dots and a BOM, so "Posted Date", "PostedDate" and "posted_date" all match.
func NormalizeHeader(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer(" ", "", "_", "", ".", "", "\t", "").Replace(s)
}

// ParseAmount parses amounts such as "1,234.56", "-60", "$12.00", "(12.00)"
// and "12.00-". An empty string returns 0 and ok=false.
func ParseAmount(s string) (v float64, ok bool, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false, nil
	}
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg = true
		s = s[1 : len(s)-1]
	}
	if strings.HasSuffix(s, "-") {
		neg = true
		s = strings.TrimSuffix(s, "-")
	}
	s = strings.NewReplacer("$", "", ",", "", " ", "").Replace(s)
	v, err = strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false, fmt.Errorf("invalid amount %q: %w", s, err)
	}
	if neg && v > 0 {
		v = -v
	}
	return v, true, nil
}

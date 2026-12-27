// Command bank-tx parses bank statements and CSV exports into normalized CSV
// or JSON on standard output.
//
//	bank-tx -source <source> [-format csv|json] [file ...]
//
// With no files, input is read from standard input.
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	banktx "github.com/muly/bank-tx"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bank-tx", flag.ContinueOnError)
	fs.SetOutput(stderr)
	source := fs.String("source", "", "input format: bofa_cc, bofa_chk, bofa_sav, td, synchrony_cc, bofa_chk_csv, bofa_cc_csv")
	format := fs.String("format", "csv", "output format: csv or json")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: bank-tx -source <source> [-format csv|json] [file ...]\n\n")
		fmt.Fprintf(stderr, "sources:\n")
		for _, s := range banktx.Sources() {
			fmt.Fprintf(stderr, "  %s\n", s)
		}
		fmt.Fprintf(stderr, "\nWith no files, input is read from standard input.\n\nflags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	src := banktx.Source(*source)
	if !src.Valid() {
		fmt.Fprintf(stderr, "bank-tx: missing or unknown -source %q\n", *source)
		fs.Usage()
		return 2
	}
	if *format != "csv" && *format != "json" {
		fmt.Fprintf(stderr, "bank-tx: unknown -format %q (csv or json)\n", *format)
		return 2
	}

	type input struct {
		name string
		r    io.Reader
	}
	var inputs []input
	if fs.NArg() == 0 {
		inputs = append(inputs, input{"stdin", stdin})
	}
	for _, name := range fs.Args() {
		f, err := os.Open(name)
		if err != nil {
			fmt.Fprintln(stderr, "bank-tx:", err)
			return 1
		}
		defer f.Close()
		inputs = append(inputs, input{name, f})
	}

	var statements []*banktx.Statement
	for _, in := range inputs {
		st, err := banktx.Parse(src, in.r)
		if err != nil {
			fmt.Fprintf(stderr, "bank-tx: %s: %v\n", in.name, err)
			return 1
		}
		statements = append(statements, st)
	}

	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(statements); err != nil {
			fmt.Fprintln(stderr, "bank-tx:", err)
			return 1
		}
		return 0
	}

	w := csv.NewWriter(stdout)
	_ = w.Write([]string{"Source", "Account", "TransactionDate", "PostingDate", "Description", "ReferenceNumber", "Address", "Amount", "RunningBalance", "Section", "StatementPeriod"})
	for _, st := range statements {
		for _, t := range st.Transactions {
			rb := ""
			if t.RunningBalance != nil {
				rb = strconv.FormatFloat(*t.RunningBalance, 'f', 2, 64)
			}
			_ = w.Write([]string{
				string(t.Source),
				t.Account,
				formatDate(t.TransactionDate),
				formatDate(t.PostingDate),
				t.Description,
				t.ReferenceNumber,
				t.Address,
				strconv.FormatFloat(t.Amount, 'f', 2, 64),
				rb,
				t.Section,
				t.StatementPeriod,
			})
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		fmt.Fprintln(stderr, "bank-tx:", err)
		return 1
	}
	return 0
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

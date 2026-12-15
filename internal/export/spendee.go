package export

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"

	"finex/internal/ledger"
	"finex/internal/money"
)

// Spendee is the CSV layout Spendee's import accepts.
var Spendee = Format{
	ID: "spendee", Name: "Spendee", Categories: true,
	Mapping: []string{
		"Date → Date (format Year/Month/Day)",
		"Type → Type",
		"Category → Category name (non-existing: Create a new Category)",
		"Amount → Amount",
		"Labels → Labels",
		"Note → Note",
	},
	Write: writeSpendee,
}

// writeSpendee writes Spendee's CSV. The Note column is the Payee, then the
// Note after a space; a blank Payee gives way to the Note. Labels are joined
// with ",", so a blank label or one containing "," is an error.
func writeSpendee(w io.Writer, rows []Row, decimals int) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"Date", "Type", "Category", "Amount", "Labels", "Note"}); err != nil {
		return err
	}
	for _, r := range rows {
		for _, l := range r.Labels {
			if err := ledger.CheckLabel(l); err != nil {
				return fmt.Errorf("spendee: %w", err)
			}
		}
		kind := "Expense"
		if r.Amount > 0 {
			kind = "Income"
		}
		note := r.Note
		if !blank(r.Payee) || r.Note == "" {
			note = join(r.Payee, r.Note)
		}
		rec := []string{r.Date.Format("2006/01/02"), kind, r.Category, money.Format(r.Amount, decimals), strings.Join(r.Labels, ","), note}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// blank reports whether s is empty or only spaces.
func blank(s string) bool { return strings.TrimSpace(s) == "" }

// join is a and b with a space between, or whichever is not empty.
func join(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + " " + b
}

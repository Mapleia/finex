// Package spendee writes rows in the CSV layout Spendee's import accepts.
package spendee

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
)

// Row is one Spendee transaction. A positive Amount is income.
type Row struct {
	Date     time.Time
	Amount   money.Minor
	Category string
	Labels   []string
	Note     string
}

// Mapping is how each CSV column is matched on Spendee's import screen.
var Mapping = []string{
	"Date → Date (format Year/Month/Day)",
	"Type → Type",
	"Category → Category name (non-existing: Create a new Category)",
	"Amount → Amount",
	"Labels → Labels",
	"Note → Note",
}

// Write writes the header and rows, amounts with the given decimals. Labels
// are joined with ",", so a blank label or one containing "," is an error; w
// may then hold a partial file.
func Write(w io.Writer, rows []Row, decimals int) error {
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
		rec := []string{r.Date.Format("2006/01/02"), kind, r.Category, money.Format(r.Amount, decimals), strings.Join(r.Labels, ","), r.Note}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

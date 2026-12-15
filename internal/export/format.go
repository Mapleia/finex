package export

import (
	"fmt"
	"io"
	"strings"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
)

// Row is one transaction in an import file. A positive Amount is income.
// Payee is the bank's description; Note holds only what finex adds: the
// transfer note for a paired row with a blank description, and the foreign
// amount. Transfer means Note starts with the transfer note, so Spendee writes
// Note without Payee.
type Row struct {
	Date            time.Time
	Amount          money.Minor
	Payee, Category string
	Labels          []string
	Note            string
	Transfer        bool
}

// Format is one budgeting app's import file layout.
type Format struct {
	ID         string   // stored in settings: "spendee", "ynab"
	Name       string   // shown to the user
	Categories bool     // the app imports categories: Build refuses uncategorized rows and reports new ones
	Steps      []string // what to do on the app's import screen after choosing the file; "{wallet}" stands for the wallet name
	// Write writes the header and rows, amounts with the given decimals. On
	// an error w may hold a partial file.
	Write func(w io.Writer, rows []Row, decimals int) error
}

// StepsFor returns f's import steps with the wallet's name filled in.
func (f Format) StepsFor(wallet string) []string {
	steps := make([]string, len(f.Steps))
	for i, s := range f.Steps {
		steps[i] = strings.ReplaceAll(s, "{wallet}", wallet)
	}
	return steps
}

// Formats lists the import formats, Spendee first.
var Formats = []Format{Spendee, YNAB}

// FormatByID returns the format with the given ID, and false if there is none.
func FormatByID(id string) (Format, bool) {
	for _, f := range Formats {
		if f.ID == id {
			return f, true
		}
	}
	return Format{}, false
}

// wallets maps every account ID to its wallet.
func wallets(accts []ledger.Account) map[string]string {
	m := make(map[string]string, len(accts))
	for _, a := range accts {
		m[a.ID] = a.Wallet
	}
	return m
}

// toRow turns x into a Row. partners is led.PairPartners for x's account and
// wallets maps account IDs to wallets. It also returns the other side's wallet
// when x is paired, else "".
func toRow(x ledger.Txn, partners map[int64]string, wallets map[string]string) (Row, string, error) {
	r := Row{Date: x.Date, Amount: x.Amount, Payee: x.Description, Category: x.Category, Labels: x.Labels}
	var other string
	if id, ok := partners[x.ID]; ok {
		if other, ok = wallets[id]; !ok {
			return Row{}, "", fmt.Errorf("transaction %d: no account %q", x.ID, id)
		}
		if blank(x.Description) {
			r.Transfer = true
			r.Note = "Transfer from " + other
			if x.Amount < 0 {
				r.Note = "Transfer to " + other
			}
		}
	}
	if x.ForeignCurrency != "" {
		d, err := money.DecimalsOf(x.ForeignCurrency)
		if err != nil {
			return Row{}, "", fmt.Errorf("transaction %d: %w", x.ID, err)
		}
		r.Note = join(r.Note, fmt.Sprintf("(%s %s @ %s)", x.ForeignCurrency, money.Format(x.ForeignAmount, d), x.Rate))
	}
	return r, other, nil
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

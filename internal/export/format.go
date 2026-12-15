package export

import (
	"fmt"
	"io"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
)

// Row is one transaction in an import file. A positive Amount is income.
// Payee is the bank's description; Note holds only what finex adds: the
// transfer note for a paired row with a blank description, and the foreign
// amount.
type Row struct {
	Date            time.Time
	Amount          money.Minor
	Payee, Category string
	Labels          []string
	Note            string
}

// Format is one budgeting app's import file layout.
type Format struct {
	ID         string   // stored in settings: "spendee", "ynab"
	Name       string   // shown to the user
	Categories bool     // the app imports categories: Build refuses uncategorized rows and reports new ones
	Mapping    []string // how each column is matched on the app's import screen
	// Write writes the header and rows, amounts with the given decimals. On
	// an error w may hold a partial file.
	Write func(w io.Writer, rows []Row, decimals int) error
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
func wallets(led *ledger.Ledger) (map[string]string, error) {
	accts, err := led.Accounts()
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(accts))
	for _, a := range accts {
		m[a.ID] = a.Wallet
	}
	return m, nil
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

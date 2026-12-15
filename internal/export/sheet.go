package export

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strings"

	"finex/internal/ledger"
	"finex/internal/money"
)

// Sheet writes every row of every account as one CSV for a spreadsheet:
// UTF-8 with a BOM, ordered by date, account ID, then row ID. It writes
// nothing to the ledger. rows is the number of rows written, header excluded.
func Sheet(led *ledger.Ledger, w io.Writer) (rows int, err error) {
	accts, err := led.Accounts()
	if err != nil {
		return 0, err
	}
	names := wallets(accts)
	type line struct {
		x   ledger.Txn
		rec []string
	}
	var lines []line
	for _, a := range accts {
		decimals, err := money.DecimalsOf(a.Currency)
		if err != nil {
			return 0, fmt.Errorf("export %s: %w", a.ID, err)
		}
		bs, ok, err := blockers(led, a)
		if err != nil {
			return 0, err
		}
		checked := "no" // also when no statement balance was checked
		if ok && len(bs) == 0 {
			checked = "yes"
		}
		partners, err := led.PairPartners(a.ID)
		if err != nil {
			return 0, err
		}
		all, err := led.Txns(a.ID)
		if err != nil {
			return 0, err
		}
		for _, x := range all {
			r, other, err := toRow(x, partners, names)
			if err != nil {
				return 0, fmt.Errorf("export %s: %w", a.ID, err)
			}
			// Amount is not plainText: a minus sign there is a number.
			lines = append(lines, line{x, []string{r.Date.Format("2006-01-02"), plainText(a.ID), plainText(a.Wallet),
				plainText(r.Payee), plainText(r.Category), plainText(strings.Join(r.Labels, ", ")), money.Format(r.Amount, decimals),
				plainText(a.Currency), plainText(other), checked, plainText(r.Note)}})
		}
	}
	slices.SortFunc(lines, func(p, q line) int {
		return cmp.Or(p.x.Date.Compare(q.x.Date), cmp.Compare(p.x.AccountID, q.x.AccountID), cmp.Compare(p.x.ID, q.x.ID))
	})

	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return 0, err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"Date", "Account", "Wallet", "Description", "Category", "Labels", "Amount", "Currency", "Transfer with", "Checked", "Note"}); err != nil {
		return 0, err
	}
	for _, l := range lines {
		if err := cw.Write(l.rec); err != nil {
			return 0, err
		}
	}
	cw.Flush()
	return len(lines), cw.Error()
}

// plainText prefixes a cell that a spreadsheet would read as a formula with
// "'", so text from a bank file can't run as one.
func plainText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

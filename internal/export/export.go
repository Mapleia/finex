// Package export picks an account's rows that haven't gone to Spendee yet,
// refuses while a statement is unproven, adds the opening-balance row on the
// first export, and records a confirmed export as a batch.
package export

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"finex/internal/export/spendee"
	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/reconcile"
)

// File is one built export: a Spendee CSV for one wallet and the ledger rows in it.
type File struct {
	AccountID, Wallet, Name string // Name: "<Wallet> YYYY-MM-DD.csv", unsafe filename chars replaced by "_"
	CSV                     []byte
	TxnIDs                  []int64
	Opening                 *money.Minor // non-nil when this file carries the opening-balance row
}

// BlockedError means the account has statements whose problems or chain
// breaks haven't been accepted. Each reason names the statement period.
type BlockedError struct{ Reasons []string }

func (e *BlockedError) Error() string {
	return "export: blocked: " + strings.Join(e.Reasons, "; ")
}

// ErrUncategorized means some rows to export have no category.
var ErrUncategorized = errors.New("export: uncategorized transactions")

// ErrNothing means the account has no rows that haven't been exported.
var ErrNothing = errors.New("export: nothing new")

// openingLabel is the category and note of the opening-balance row.
const openingLabel = "Opening balance"

// Build makes the Spendee file for acct's unexported rows dated on or after
// acct.Start. today names the file. The ledger is not changed; Confirm records
// the export once the user has imported it.
func Build(led *ledger.Ledger, acct ledger.Account, today time.Time) (File, error) {
	sts, err := led.Statements(acct.ID)
	if err != nil {
		return File{}, err
	}
	if reasons := blockers(sts); len(reasons) > 0 {
		return File{}, &BlockedError{Reasons: reasons}
	}

	all, err := led.Txns(acct.ID)
	if err != nil {
		return File{}, err
	}
	start := ""
	if !acct.Start.IsZero() {
		start = acct.Start.Format(time.DateOnly)
	}
	var picked []ledger.Txn
	uncategorized := 0
	for _, x := range all {
		if x.BatchID != 0 || x.Date.Format(time.DateOnly) < start {
			continue
		}
		picked = append(picked, x)
		if x.Category == "" {
			uncategorized++
		}
	}
	if len(picked) == 0 {
		return File{}, ErrNothing
	}
	if uncategorized > 0 {
		return File{}, fmt.Errorf("%w: %d of %d rows have no category", ErrUncategorized, uncategorized, len(picked))
	}

	f := File{AccountID: acct.ID, Wallet: acct.Wallet, Name: fileName(acct.Wallet, today)}
	var rows []spendee.Row
	hasBatch, err := led.HasBatch(acct.ID)
	if err != nil {
		return File{}, err
	}
	if !hasBatch {
		opening, err := openingBalance(sts, all, picked[0])
		if err != nil {
			return File{}, fmt.Errorf("export %s: %w", acct.ID, err)
		}
		if opening != 0 {
			f.Opening = &opening
			rows = append(rows, spendee.Row{Date: picked[0].Date, Amount: opening, Category: openingLabel, Note: openingLabel})
		}
	}
	for _, x := range picked {
		note := x.Description
		if x.ForeignCurrency != "" {
			d, ok := money.Decimals(x.ForeignCurrency)
			if !ok {
				return File{}, fmt.Errorf("export %s: transaction %d: unsupported currency %q", acct.ID, x.ID, x.ForeignCurrency)
			}
			note += fmt.Sprintf(" (%s %s @ %s)", x.ForeignCurrency, money.Format(x.ForeignAmount, d), x.Rate)
		}
		rows = append(rows, spendee.Row{Date: x.Date, Amount: x.Amount, Category: x.Category, Labels: x.Labels, Note: note})
		f.TxnIDs = append(f.TxnIDs, x.ID)
	}

	decimals, ok := money.Decimals(acct.Currency)
	if !ok {
		return File{}, fmt.Errorf("export %s: unsupported currency %q", acct.ID, acct.Currency)
	}
	var buf bytes.Buffer
	if err := spendee.Write(&buf, rows, decimals); err != nil {
		return File{}, fmt.Errorf("export %s: %w", acct.ID, err)
	}
	f.CSV = buf.Bytes()
	return f, nil
}

// blockers names every statement with unaccepted problems, and every
// statement that opens away from the previous one's closing without a note.
func blockers(sts []ledger.Statement) []string {
	var reasons []string
	links := make([]reconcile.Link, len(sts))
	for i, s := range sts {
		links[i] = reconcile.Link{From: s.From, To: s.To, Opening: s.Opening, Closing: s.Closing}
		if len(s.Problems) > 0 && s.AcceptNote == "" {
			reasons = append(reasons, fmt.Sprintf("the statement for %s has problems that haven't been accepted", period(s)))
		}
	}
	for _, b := range reconcile.Chain(links) {
		if s := sts[b.Index]; s.AcceptNote == "" {
			reasons = append(reasons, fmt.Sprintf("the statement for %s doesn't open where the one before it closed", period(s)))
		}
	}
	return reasons
}

func period(s ledger.Statement) string {
	return s.From.Format(time.DateOnly) + " to " + s.To.Format(time.DateOnly)
}

// openingBalance is the balance just before first: the earliest printed
// opening plus every stored row dated before first. Statements may overlap,
// and a row seen twice is stored once, so the stored rows are summed rather
// than any later statement's own opening.
func openingBalance(sts []ledger.Statement, all []ledger.Txn, first ledger.Txn) (money.Minor, error) {
	var opening *money.Minor
	for _, s := range sts { // sorted by From
		if s.Opening != nil {
			opening = s.Opening
			break
		}
	}
	if opening == nil {
		return 0, errors.New("no opening balance is known: no statement for this account prints one")
	}
	bal := *opening
	cut := first.Date.Format(time.DateOnly)
	for _, x := range all {
		if x.Date.Format(time.DateOnly) < cut {
			bal += x.Amount
		}
	}
	return bal, nil
}

// fileName is "<wallet> YYYY-MM-DD.csv" with characters Windows refuses in
// file names replaced by "_".
func fileName(wallet string, today time.Time) string {
	safe := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, wallet)
	return safe + " " + today.Format(time.DateOnly) + ".csv"
}

// Confirm records f as imported into Spendee. It backs the ledger up into
// backupDir first; if the backup fails, nothing is recorded.
func Confirm(led *ledger.Ledger, backupDir string, f File, now time.Time) error {
	if _, err := led.Backup(backupDir, now); err != nil {
		return fmt.Errorf("export %s: backup before confirming: %w", f.AccountID, err)
	}
	if _, err := led.ConfirmBatch(f.AccountID, f.TxnIDs, f.Opening, now); err != nil {
		return fmt.Errorf("export %s: confirming: %w", f.AccountID, err)
	}
	return nil
}

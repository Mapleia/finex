// Package export picks an account's rows that haven't been exported yet,
// refuses while a statement is unproven, works out the wallet's starting
// amount on the first export, writes them in a budgeting app's import format,
// and records a confirmed export as a batch. Sheet writes every row of every
// account for a spreadsheet.
package export

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/reconcile"
	"finex/internal/statement"
)

// File is one built export: an import file for one wallet and the ledger rows in it.
type File struct {
	AccountID, Wallet, Name string // Name: "<Wallet> YYYY-MM-DD.csv", unsafe filename chars replaced by "_"
	CSV                     []byte
	TxnIDs                  []int64
	Opening                 *money.Minor // first export only: the wallet's starting amount; nil when 0
	Anchor                  time.Time    // first export only: From of the statement whose Opening it used
	NewCategories           []string     // categories in the file missing from led.Categories(), sorted; nil when the format takes none
	// MaybeTransfers is the MaybeTransfers count, information only. For a
	// format that takes categories, a successful Build refuses uncategorized
	// rows, so it counts only the unpaired rows categorized Transfer or by a rule.
	MaybeTransfers int
}

// BlockerKind says which check produced a Blocker.
type BlockerKind string

// The blocker kinds.
const (
	KindProblems BlockerKind = "problems" // the statement has unaccepted problems
	KindChain    BlockerKind = "chain"    // it opens away from the previous closing
	KindFinal    BlockerKind = "final"    // the stored rows don't reach the latest closing
)

// Blocker is one statement that keeps the account from exporting.
type Blocker struct {
	StatementID int64
	Period      string // the statement's "From to To"
	Reason      string // short, without the period: the page groups reasons under it
	Kind        BlockerKind
}

// String is the blocker with its period, as BlockedError reports it.
func (b Blocker) String() string { return b.Period + ": " + b.Reason }

// BlockedError means Blockers listed statements; Reasons are their reasons.
type BlockedError struct{ Reasons []string }

func (e *BlockedError) Error() string {
	return "export: blocked: " + strings.Join(e.Reasons, "; ")
}

// ErrUncategorized means some rows to export have no category.
var ErrUncategorized = errors.New("export: uncategorized transactions")

// ErrNothing means the account has no rows that haven't been exported.
var ErrNothing = errors.New("export: nothing new")

// Build makes the import file in format f for every unexported row of acct.
// today names the file. Only a format that takes categories refuses
// uncategorized rows and reports new ones. The ledger is not changed; Confirm
// records the export once the user has imported it.
func Build(led *ledger.Ledger, acct ledger.Account, today time.Time, f Format) (File, error) {
	bs, err := Blockers(led, acct)
	if err != nil {
		return File{}, err
	}
	if len(bs) > 0 {
		blocked := &BlockedError{}
		for _, b := range bs {
			blocked.Reasons = append(blocked.Reasons, b.String())
		}
		return File{}, blocked
	}
	sts, err := led.Statements(acct.ID)
	if err != nil {
		return File{}, err
	}

	all, err := led.Txns(acct.ID)
	if err != nil {
		return File{}, err
	}
	var picked []ledger.Txn
	uncategorized := 0
	for _, x := range all {
		if x.BatchID != 0 {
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
	if f.Categories && uncategorized > 0 {
		return File{}, fmt.Errorf("%w: %d of %d rows have no category", ErrUncategorized, uncategorized, len(picked))
	}

	file := File{AccountID: acct.ID, Wallet: acct.Wallet, Name: fileName(acct.Wallet, today)}
	var rows []Row
	hasBatch, err := led.HasBatch(acct.ID)
	if err != nil {
		return File{}, err
	}
	if !hasBatch {
		opening, anchor, err := startingAmount(acct, sts, all)
		if err != nil {
			return File{}, fmt.Errorf("export %s: %w", acct.ID, err)
		}
		file.Anchor = anchor
		if opening != 0 {
			file.Opening = &opening
		}
	}
	partners, err := led.PairPartners(acct.ID)
	if err != nil {
		return File{}, err
	}
	file.MaybeTransfers = countMaybeTransfers(all, partners)
	accts, err := led.Accounts()
	if err != nil {
		return File{}, err
	}
	names := wallets(accts)
	for _, x := range picked {
		r, _, err := toRow(x, partners, names)
		if err != nil {
			return File{}, fmt.Errorf("export %s: %w", acct.ID, err)
		}
		rows = append(rows, r)
		file.TxnIDs = append(file.TxnIDs, x.ID)
	}

	if f.Categories {
		if file.NewCategories, err = newCategories(led, rows); err != nil {
			return File{}, err
		}
	}

	decimals, err := money.DecimalsOf(acct.Currency)
	if err != nil {
		return File{}, fmt.Errorf("export %s: %w", acct.ID, err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf, rows, decimals); err != nil {
		return File{}, fmt.Errorf("export %s: %w", acct.ID, err)
	}
	file.CSV = buf.Bytes()
	return file, nil
}

// Blockers lists the account's statements with unaccepted problems, then
// those that open away from the previous closing without a note (the later
// statement of each break), then the latest statements with a closing balance
// that the stored rows don't add up to, unless accepted. A statement can be
// listed more than once, once per reason.
func Blockers(led *ledger.Ledger, acct ledger.Account) ([]Blocker, error) {
	out, _, err := blockers(led, acct)
	return out, err
}

// blockers is Blockers, plus whether the final balance check compared the
// rows with a statement's closing balance at all.
func blockers(led *ledger.Ledger, acct ledger.Account) (out []Blocker, checked bool, err error) {
	decimals, err := money.DecimalsOf(acct.Currency)
	if err != nil {
		return nil, false, fmt.Errorf("export %s: %w", acct.ID, err)
	}
	sts, err := led.Statements(acct.ID)
	if err != nil {
		return nil, false, err
	}
	all, err := led.Txns(acct.ID)
	if err != nil {
		return nil, false, err
	}
	links := make([]reconcile.Link, len(sts))
	for i, s := range sts {
		links[i] = reconcile.Link{From: s.From, To: s.To, Opening: s.Opening, Closing: s.Closing}
		if len(s.Problems) > 0 && s.AcceptNote == "" {
			out = append(out, Blocker{s.ID, period(s), "problems not accepted", KindProblems})
		}
	}
	for _, b := range reconcile.Chain(links) {
		if s := sts[b.Index]; s.AcceptNote == "" {
			out = append(out, Blocker{s.ID, period(s), "opens away from the previous closing", KindChain})
		}
	}
	final, checked := finalBalance(sts, all, decimals)
	return append(out, final...), checked, nil
}

// finalBalance checks the statements with the latest To that print a Closing:
// a baseline plus the stored rows from it up to that To must equal it. This
// catches a row stored twice across overlapping files, which the per-statement
// and chain checks miss. The baseline is the newest accepted statement ending
// by that To (see baseline), else the opening balance. With neither it checks
// nothing and checked is false; Build reports a missing opening itself.
func finalBalance(sts []ledger.Statement, all []ledger.Txn, decimals int) (out []Blocker, checked bool) {
	var latest []ledger.Statement
	for _, s := range sts {
		switch {
		case s.Closing == nil:
		case len(latest) == 0 || s.To.After(latest[0].To):
			latest = []ledger.Statement{s}
		case s.To.Equal(latest[0].To):
			latest = append(latest, s)
		}
	}
	if len(latest) == 0 {
		return nil, false
	}
	to := latest[0].To
	bal, counts, ok := baseline(sts, to)
	if !ok {
		opening, _, err := openingBalance(sts, all)
		if err != nil {
			return nil, false
		}
		bal, counts = opening, func(time.Time) bool { return true }
	}
	for _, x := range all {
		if d := statement.Day(x.Date, x.Posted); counts(d) && !d.After(to) {
			bal += x.Amount
		}
	}
	for _, s := range latest {
		if bal != *s.Closing && s.AcceptNote == "" {
			out = append(out, Blocker{s.ID, period(s), fmt.Sprintf("rows add up to %s, statement closes at %s",
				money.Format(bal, decimals), money.Format(*s.Closing, decimals)), KindFinal})
		}
	}
	return out, true
}

// baseline is where the final balance check starts once the user has accepted
// a statement: the newest accepted statement whose To is not after to. Its
// printed Closing is the bank's balance on its To, so rows after that day are
// counted; whatever was accepted inside it (a gap before it, or rows that
// don't add up) can't block later months. A statement printing only Opening
// starts there and counts rows from its From. counts says which row days follow
// the baseline. ok is false when no accepted statement prints a balance.
func baseline(sts []ledger.Statement, to time.Time) (bal money.Minor, counts func(time.Time) bool, ok bool) {
	var base *ledger.Statement
	for i, s := range sts {
		if s.AcceptNote == "" || s.To.After(to) || (s.Closing == nil && s.Opening == nil) {
			continue
		}
		if base == nil || s.To.After(base.To) {
			base = &sts[i]
		}
	}
	switch {
	case base == nil:
		return 0, nil, false
	case base.Closing != nil:
		end := base.To
		return *base.Closing, func(d time.Time) bool { return d.After(end) }, true
	default:
		from := base.From
		return *base.Opening, func(d time.Time) bool { return !d.Before(from) }, true
	}
}

// newCategories returns the rows' categories missing from the ledger's list,
// sorted and each once.
func newCategories(led *ledger.Ledger, rows []Row) ([]string, error) {
	known, err := led.Categories()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		if !slices.Contains(known, r.Category) && !slices.Contains(out, r.Category) {
			out = append(out, r.Category)
		}
	}
	slices.Sort(out)
	return out, nil
}

func period(s ledger.Statement) string {
	return s.From.Format(time.DateOnly) + " to " + s.To.Format(time.DateOnly)
}

// StartingAmount is the wallet's starting amount in the budgeting app: the amount stored
// with its first export, or before one, what the first export would record.
// It is nil when no opening balance is known.
func StartingAmount(led *ledger.Ledger, acct ledger.Account) (*money.Minor, error) {
	stored, exported, err := led.ExportOpening(acct.ID)
	if err != nil {
		return nil, err
	}
	if exported {
		return &stored, nil
	}
	sts, err := led.Statements(acct.ID)
	if err != nil {
		return nil, err
	}
	all, err := led.Txns(acct.ID)
	if err != nil {
		return nil, err
	}
	return BalanceStart(led, acct, sts, all)
}

// BalanceStart is the amount that gives the wallet's balance once every row in
// all is added. sts and all are the account's statements and rows. It is the
// starting amount, except that once the wallet is exported it is worked out
// again from the statements since the first export's anchor: the amount stored
// then already counts an older row stored after that export was built. It is
// nil when no opening balance is known.
func BalanceStart(led *ledger.Ledger, acct ledger.Account, sts []ledger.Statement, all []ledger.Txn) (*money.Minor, error) {
	anchor, exported, err := led.ExportAnchor(acct.ID)
	if err != nil {
		return nil, err
	}
	if exported {
		sts = slices.DeleteFunc(slices.Clone(sts), func(s ledger.Statement) bool { return s.From.Before(anchor) })
	}
	m, _, err := startingAmount(acct, sts, all)
	if err != nil {
		return nil, nil // the only error: no statement prints an opening
	}
	return &m, nil
}

// startingAmount is openingBalance, except that investment and mirrored
// wallets without one start at 0 on their earliest statement: they count net
// contributions.
func startingAmount(acct ledger.Account, sts []ledger.Statement, all []ledger.Txn) (money.Minor, time.Time, error) {
	m, anchor, err := openingBalance(sts, all)
	if err != nil && len(sts) > 0 && (acct.Kind == statement.Investment || acct.Kind == statement.Mirrored) {
		return 0, sts[0].From, nil
	}
	return m, anchor, err
}

// openingBalance is the balance before the first stored row: the Opening of
// the earliest statement that prints one, less the stored rows posted (or, with
// no posting date, dated) before its From. It also returns that From. Periods
// are in posting dates, so a card row bought before From but posted after it is
// inside. Stored rows are summed, not later openings, because a row in
// overlapping statements is stored once.
func openingBalance(sts []ledger.Statement, all []ledger.Txn) (money.Minor, time.Time, error) {
	for _, s := range sts { // sorted by From
		if s.Opening == nil {
			continue
		}
		bal := *s.Opening
		for _, x := range all {
			if statement.Day(x.Date, x.Posted).Before(s.From) {
				bal -= x.Amount
			}
		}
		return bal, s.From, nil
	}
	return 0, time.Time{}, errors.New("no opening balance is known: no statement for this account prints one")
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

// Confirm records f as imported into the budgeting app. The caller backs the ledger up
// first, outside any transaction (see ledger.Atomic).
func Confirm(led *ledger.Ledger, f File, now time.Time) error {
	if _, err := led.ConfirmBatch(f.AccountID, f.TxnIDs, f.Opening, f.Anchor, now); err != nil {
		return fmt.Errorf("export %s: confirming: %w", f.AccountID, err)
	}
	return nil
}

// MaybeTransfers counts the account's rows that could still be transfers to a
// wallet not imported yet: unexported, in no unrefused pair, and movable
// (ledger.Txn.Movable). It is information only.
func MaybeTransfers(led *ledger.Ledger, acct ledger.Account) (int, error) {
	all, err := led.Txns(acct.ID)
	if err != nil {
		return 0, err
	}
	partners, err := led.PairPartners(acct.ID)
	if err != nil {
		return 0, err
	}
	return countMaybeTransfers(all, partners), nil
}

// countMaybeTransfers is MaybeTransfers over loaded rows and pair partners.
func countMaybeTransfers(all []ledger.Txn, partners map[int64]string) int {
	n := 0
	for _, x := range all {
		_, paired := partners[x.ID]
		if x.BatchID == 0 && !paired && x.Movable() {
			n++
		}
	}
	return n
}

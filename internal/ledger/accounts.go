package ledger

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// Account is one set-up account: where its statements come from and which
// Spendee wallet its rows are exported to.
type Account struct {
	ID          string // stable slug, e.g. "rbc-visa"
	Institution string
	Kind        statement.Kind
	Formats     []string // parser IDs
	Currency    string
	Wallet      string    // Spendee wallet name
	Match       string    // identifier suffixes, comma-separated, e.g. "4321, 8765" or a Wise balance id
	Start       time.Time // backfill hint, zero = none; never decides what is exported
}

// trimmed returns a with surrounding spaces removed from its text fields, so
// " rbc-visa" and "rbc-visa" are one account and a wallet name matches Spendee's.
// Match becomes its items joined with ", ".
func (a Account) trimmed() Account {
	a.ID = strings.TrimSpace(a.ID)
	a.Institution = strings.TrimSpace(a.Institution)
	a.Wallet = strings.TrimSpace(a.Wallet)
	a.Match = strings.Join(MatchItems(a.Match), ", ")
	return a
}

// MatchItems splits a comma-separated Match into its items: each trimmed,
// blanks dropped, and later case-insensitive repeats dropped.
func MatchItems(match string) []string {
	var items []string
	for _, s := range strings.Split(match, ",") {
		s = strings.TrimSpace(s)
		if s != "" && !slices.ContainsFunc(items, func(t string) bool { return strings.EqualFold(s, t) }) {
			items = append(items, s)
		}
	}
	return items
}

// matchConflict refuses a Match item that would fit the same statement as an
// item of another account sharing a format and the currency: an equal item
// (ignoring case), or one that ends with the other.
func (l *Ledger) matchConflict(a Account) error {
	items := MatchItems(a.Match)
	if len(items) == 0 {
		return nil
	}
	others, err := l.Accounts()
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.ID == a.ID || o.Currency != a.Currency || !slices.ContainsFunc(o.Formats, func(f string) bool { return slices.Contains(a.Formats, f) }) {
			continue
		}
		for _, x := range items {
			for _, y := range MatchItems(o.Match) {
				lx, ly := strings.ToLower(x), strings.ToLower(y)
				if lx == ly {
					return fmt.Errorf("account Match: %q is already listed by wallet %q", x, o.Wallet)
				}
				if strings.HasSuffix(lx, ly) || strings.HasSuffix(ly, lx) {
					return fmt.Errorf("account Match: %q and %q of wallet %q end alike, so one statement would fit both", x, y, o.Wallet)
				}
			}
		}
	}
	return nil
}

// validate checks a (already trimmed) against the parser registry. Each error
// names the field.
func (a Account) validate(reg *statement.Registry) error {
	if a.ID == "" {
		return errors.New("account ID is empty")
	}
	if a.Wallet == "" {
		return errors.New("account Wallet is empty")
	}
	if _, ok := money.Decimals(a.Currency); !ok {
		return fmt.Errorf("account Currency %q is not supported", a.Currency)
	}
	if !slices.Contains(kinds, a.Kind) {
		return fmt.Errorf("account Kind %q is not supported", a.Kind)
	}
	if a.Kind == statement.Mirrored {
		// A mirrored wallet has no statements of its own: its rows are
		// generated from tracked rows, so no parser or Match applies.
		if a.Institution == "" {
			return errors.New("account Institution is empty")
		}
		if len(a.Formats) != 0 {
			return errors.New("account Formats must be empty for a mirrored wallet")
		}
		if a.Match != "" {
			return errors.New("account Match must be empty for a mirrored wallet")
		}
		return nil
	}
	if len(a.Formats) == 0 {
		return errors.New("account Formats is empty")
	}
	for i, id := range a.Formats {
		if slices.Contains(a.Formats[:i], id) {
			return fmt.Errorf("account Formats: parser %q is listed twice", id)
		}
		p, ok := reg.ByID(id)
		if !ok {
			return fmt.Errorf("account Formats: unknown parser %q", id)
		}
		if !slices.Contains(p.Kinds, a.Kind) {
			return fmt.Errorf("account Formats: parser %q does not handle Kind %q", id, a.Kind)
		}
		if p.Institution != a.Institution {
			return fmt.Errorf("account Institution %q does not match parser %q, which reads %s statements", a.Institution, id, p.Institution)
		}
	}
	return nil
}

// kinds are the statement kinds an account can have.
var kinds = []statement.Kind{
	statement.Chequing, statement.Savings, statement.Credit, statement.Prepaid,
	statement.Multicurrency, statement.Investment, statement.Mirrored,
}

// AddAccount stores a new account. It fails if the ID is already taken.
func (l *Ledger) AddAccount(reg *statement.Registry, a Account) error {
	a = a.trimmed()
	if err := a.validate(reg); err != nil {
		return err
	}
	if _, exists, err := l.Account(a.ID); err != nil {
		return err
	} else if exists {
		return fmt.Errorf("account ID %q already exists", a.ID)
	}
	if err := l.matchConflict(a); err != nil {
		return err
	}
	formats, _ := json.Marshal(a.Formats)
	_, err := l.db.Exec(`INSERT INTO accounts (id, institution, kind, formats, currency, wallet, match, start)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Institution, a.Kind, string(formats), a.Currency, a.Wallet, a.Match, formatDate(a.Start))
	return err
}

// UpdateAccount replaces every field of the account with a.ID, which never
// changes. It fails if there is no such account. Once the account has been
// exported, has a live pair or, when mirrored, has rows, Currency is locked
// (see currencyLock). Once it has rows, Kind can't change to or from Mirrored.
func (l *Ledger) UpdateAccount(reg *statement.Registry, a Account) error {
	a = a.trimmed()
	if err := a.validate(reg); err != nil {
		return err
	}
	old, exists, err := l.Account(a.ID)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("account ID %q does not exist", a.ID)
	}
	if a.Currency != old.Currency {
		if err := l.currencyLock(old); err != nil {
			return err
		}
	}
	if (a.Kind == statement.Mirrored) != (old.Kind == statement.Mirrored) {
		var hasRows bool
		if err := l.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM txns WHERE account_id=?)`, a.ID).Scan(&hasRows); err != nil {
			return err
		}
		if hasRows {
			return fmt.Errorf("account Kind can't change to or from %q: account %q has rows", statement.Mirrored, a.ID)
		}
	}
	if err := l.matchConflict(a); err != nil {
		return err
	}
	formats, _ := json.Marshal(a.Formats)
	_, err = l.db.Exec(`UPDATE accounts SET institution=?, kind=?, formats=?, currency=?, wallet=?, match=?, start=?
		WHERE id=?`,
		a.Institution, a.Kind, string(formats), a.Currency, a.Wallet, a.Match, formatDate(a.Start), a.ID)
	return err
}

// currencyLock refuses a currency change of account a once it has been
// exported, has a live pair, or, when mirrored, has rows: their amounts and
// pairs were made in the old currency.
func (l *Ledger) currencyLock(a Account) error {
	var exported, paired, rows bool
	if err := l.db.QueryRow(`SELECT
		EXISTS (SELECT 1 FROM batches WHERE account_id=?1),
		EXISTS (SELECT 1 FROM pairs p JOIN txns t ON t.id IN (p.out_id, p.in_id) WHERE p.refused = 0 AND t.account_id=?1),
		EXISTS (SELECT 1 FROM txns WHERE account_id=?1)`, a.ID).Scan(&exported, &paired, &rows); err != nil {
		return err
	}
	switch {
	case exported:
		return fmt.Errorf("account Currency can't change: account %q has been exported in %s", a.ID, a.Currency)
	case paired:
		return fmt.Errorf("account Currency can't change: account %q has rows paired as transfers in %s", a.ID, a.Currency)
	case rows && a.Kind == statement.Mirrored:
		return fmt.Errorf("account Currency can't change: mirrored account %q has rows in %s", a.ID, a.Currency)
	}
	return nil
}

// RemoveAccount deletes an account that has never been exported, with its
// ingested statements and transactions and any file left with no statement,
// in one SQL transaction. An exported account is refused. Its pairs, pair
// rules and mirror refusals go too, with the rows generated from its rows in
// mirrored wallets; see removePairs.
func (l *Ledger) RemoveAccount(id string) error {
	if id == "" {
		return errors.New("account ID is empty")
	}
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists, exported bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM accounts WHERE id=?), EXISTS (SELECT 1 FROM batches WHERE account_id=?)`,
		id, id).Scan(&exists, &exported); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("account ID %q does not exist", id)
	}
	if exported {
		return fmt.Errorf("account %q has been exported and can't be removed", id)
	}
	if err := removePairs(tx, id); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT DISTINCT file_sha FROM statements WHERE account_id=?`, id)
	if err != nil {
		return err
	}
	var shas []string
	for rows.Next() {
		var sha string
		if err := rows.Scan(&sha); err != nil {
			rows.Close()
			return err
		}
		shas = append(shas, sha)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM txns WHERE account_id=?`, `DELETE FROM statements WHERE account_id=?`} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	for _, sha := range shas {
		if _, err := tx.Exec(`DELETE FROM files WHERE sha=? AND sha NOT IN (SELECT file_sha FROM statements)`, sha); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM accounts WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// removePairs deletes, for account id about to be removed: the generated
// rows mirror-paired with its rows, every pair touching its rows, the pair
// rules naming it and its mirror refusals. The other side of each live pair
// loses TransferCategory when unexported. It refuses when one of those
// generated rows is already exported.
func removePairs(tx *sql.Tx, id string) error {
	var wallet string
	err := tx.QueryRow(`SELECT a.wallet FROM pairs p
		JOIN txns s ON s.id IN (p.out_id, p.in_id) AND s.account_id = ?
		JOIN txns g ON g.id IN (p.out_id, p.in_id) AND g.id <> s.id
		JOIN accounts a ON a.id = g.account_id AND a.kind = ?
		WHERE p.how = ? AND g.batch_id IS NOT NULL LIMIT 1`, id, statement.Mirrored, ByMirror).Scan(&wallet)
	if err == nil {
		return fmt.Errorf("its rows are mirrored into wallet %q, which is already in Spendee", wallet)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// The other side of every pair touching the account's rows, and whether it
	// is a generated row to delete or a live pair's side to reset.
	rows, err := tx.Query(`SELECT o.id, p.refused = 0, p.how = ? AND a.kind = ? AND o.account_id <> ? FROM pairs p
		JOIN txns s ON s.id IN (p.out_id, p.in_id) AND s.account_id = ?
		JOIN txns o ON o.id IN (p.out_id, p.in_id) AND o.id <> s.id
		JOIN accounts a ON a.id = o.account_id`, ByMirror, statement.Mirrored, id, id)
	if err != nil {
		return err
	}
	var generated, reset []int64
	for rows.Next() {
		var other int64
		var live, gen bool
		if err := rows.Scan(&other, &live, &gen); err != nil {
			rows.Close()
			return err
		}
		switch {
		case gen:
			generated = append(generated, other)
		case live:
			reset = append(reset, other)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM pairs WHERE out_id IN (SELECT id FROM txns WHERE account_id=?)
		OR in_id IN (SELECT id FROM txns WHERE account_id=?)`, id, id); err != nil {
		return err
	}
	for _, g := range generated {
		if err := deleteGenerated(tx, g); err != nil {
			return err
		}
	}
	if err := clearTransfer(tx, reset...); err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM pair_rules WHERE account_id=?1 OR other_account_id=?1`,
		`DELETE FROM mirror_refusals WHERE account_id=?1 OR txn_id IN (SELECT id FROM txns WHERE account_id=?1)`,
	} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return nil
}

const accountCols = `id, institution, kind, formats, currency, wallet, match, start`

// Accounts returns every account, ordered by ID.
func (l *Ledger) Accounts() ([]Account, error) {
	rows, err := l.db.Query(`SELECT ` + accountCols + ` FROM accounts ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Account returns the account with the given ID, and false if there is none.
func (l *Ledger) Account(id string) (Account, bool, error) {
	a, err := scanAccount(l.db.QueryRow(`SELECT `+accountCols+` FROM accounts WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, false, nil
	}
	if err != nil {
		return Account{}, false, err
	}
	return a, true, nil
}

// scanner is the Scan method shared by *sql.Row and *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

func scanAccount(s scanner) (Account, error) {
	var a Account
	var formats, start string
	if err := s.Scan(&a.ID, &a.Institution, &a.Kind, &formats, &a.Currency, &a.Wallet, &a.Match, &start); err != nil {
		return Account{}, err
	}
	if err := json.Unmarshal([]byte(formats), &a.Formats); err != nil {
		return Account{}, fmt.Errorf("account %q formats: %w", a.ID, err)
	}
	if start != "" {
		t, err := time.Parse(time.DateOnly, start)
		if err != nil {
			return Account{}, fmt.Errorf("account %q start: %w", a.ID, err)
		}
		a.Start = t
	}
	return a, nil
}

// formatDate stores a date; the zero time is stored as "".
func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

// SetCategories replaces the category list. Names are trimmed; empty names
// and repeats are dropped; the given order is kept.
func (l *Ledger) SetCategories(names []string) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM categories`); err != nil {
		return err
	}
	seen := map[string]bool{}
	pos := 0
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		if _, err := tx.Exec(`INSERT INTO categories (position, name) VALUES (?, ?)`, pos, n); err != nil {
			return err
		}
		pos++
	}
	return tx.Commit()
}

// Categories returns the category names in the order they were set.
func (l *Ledger) Categories() ([]string, error) {
	rows, err := l.db.Query(`SELECT name FROM categories ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Setting returns the value stored for key, or "" when it is unset.
func (l *Ledger) Setting(key string) (string, error) {
	var v string
	err := l.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetSetting stores value for key, replacing any earlier value.
func (l *Ledger) SetSetting(key, value string) error {
	_, err := l.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

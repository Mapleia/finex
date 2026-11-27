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
	Match       string    // identifier suffix, e.g. "4321" or a Wise balance id
	Start       time.Time // zero = no start date; rows before it are never exported
}

// trimmed returns a with surrounding spaces removed from its text fields, so
// " rbc-visa" and "rbc-visa" are one account and a wallet name matches Spendee's.
func (a Account) trimmed() Account {
	a.ID = strings.TrimSpace(a.ID)
	a.Institution = strings.TrimSpace(a.Institution)
	a.Wallet = strings.TrimSpace(a.Wallet)
	a.Match = strings.TrimSpace(a.Match)
	return a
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
	if len(a.Formats) == 0 {
		return errors.New("account Formats is empty")
	}
	for _, id := range a.Formats {
		p, ok := reg.ByID(id)
		if !ok {
			return fmt.Errorf("account Formats: unknown parser %q", id)
		}
		if !slices.Contains(p.Kinds, a.Kind) {
			return fmt.Errorf("account Formats: parser %q does not handle Kind %q", id, a.Kind)
		}
	}
	return nil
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
	formats, _ := json.Marshal(a.Formats)
	_, err := l.db.Exec(`INSERT INTO accounts (id, institution, kind, formats, currency, wallet, match, start)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Institution, a.Kind, string(formats), a.Currency, a.Wallet, a.Match, formatDate(a.Start))
	return err
}

// UpdateAccount replaces every field of the account with a.ID. It fails if
// there is no such account. The ID is the key, so it never changes. Once the
// account has been exported, Currency and Start are fixed too: the exported
// opening balance and amounts depend on them.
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
	exported, err := l.HasBatch(a.ID)
	if err != nil {
		return err
	}
	if exported && a.Currency != old.Currency {
		return fmt.Errorf("account Currency can't change: account %q has been exported in %s", a.ID, old.Currency)
	}
	if exported && formatDate(a.Start) != formatDate(old.Start) {
		return fmt.Errorf("account Start can't change: account %q has been exported, and its opening balance depends on Start", a.ID)
	}
	formats, _ := json.Marshal(a.Formats)
	_, err = l.db.Exec(`UPDATE accounts SET institution=?, kind=?, formats=?, currency=?, wallet=?, match=?, start=?
		WHERE id=?`,
		a.Institution, a.Kind, string(formats), a.Currency, a.Wallet, a.Match, formatDate(a.Start), a.ID)
	return err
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

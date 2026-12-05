package ledger

import (
	"errors"
	"fmt"
	"time"
)

// MarkKind is a user's backfill decision about an account's history.
type MarkKind string

// The backfill marks.
const (
	MarkFirst       MarkKind = "first"       // the statement is the account's first since it opened
	MarkNoOlder     MarkKind = "no-older"    // the bank has nothing older than the statement
	MarkUnavailable MarkKind = "unavailable" // the period can't be had from the bank
)

// BackfillMark is one stored backfill decision. It is only a decision: the
// missing list and the next statement to fetch are derived from the
// statements each time (see internal/backfill).
type BackfillMark struct {
	Kind        MarkKind
	StatementID int64     // first and no-older; 0 for unavailable
	From, To    time.Time // unavailable; zero for the others
}

// AddBackfillMark stores m for the account. It refuses an unknown account or
// kind, a first or no-older mark without a statement of that account (or with
// dates), an unavailable mark with a statement or without a From and To in
// order, and a mark already stored.
func (l *Ledger) AddBackfillMark(accountID string, m BackfillMark) error {
	if accountID == "" {
		return errors.New("account ID is empty")
	}
	switch m.Kind {
	case MarkFirst, MarkNoOlder:
		if m.StatementID == 0 {
			return fmt.Errorf("a %q mark needs a statement", m.Kind)
		}
		if !m.From.IsZero() || !m.To.IsZero() {
			return fmt.Errorf("a %q mark takes no dates", m.Kind)
		}
	case MarkUnavailable:
		if m.StatementID != 0 {
			return errors.New("an unavailable mark takes no statement")
		}
		if m.From.IsZero() || m.To.IsZero() {
			return errors.New("an unavailable mark needs a From and a To")
		}
		if m.From.After(m.To) {
			return errors.New("an unavailable mark's From is after its To")
		}
	default:
		return fmt.Errorf("unknown backfill mark %q", m.Kind)
	}
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if ok, err := exists(tx, `SELECT 1 FROM accounts WHERE id=?`, accountID); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("account ID %q does not exist", accountID)
	}
	if m.StatementID != 0 {
		if ok, err := exists(tx, `SELECT 1 FROM statements WHERE id=? AND account_id=?`, m.StatementID, accountID); err != nil {
			return err
		} else if !ok {
			return fmt.Errorf("account %q has no statement %d", accountID, m.StatementID)
		}
	}
	res, err := tx.Exec(`INSERT INTO backfill_marks (account_id, kind, statement_id, from_date, to_date)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		accountID, m.Kind, m.StatementID, formatDate(m.From), formatDate(m.To))
	if err != nil {
		return err
	}
	if err := mustAffect(res, "the backfill mark is already stored"); err != nil {
		return err
	}
	return tx.Commit()
}

// RemoveBackfillMark deletes the account's mark equal to m. A mark that
// isn't stored is an error.
func (l *Ledger) RemoveBackfillMark(accountID string, m BackfillMark) error {
	if accountID == "" {
		return errors.New("account ID is empty")
	}
	res, err := l.q().Exec(`DELETE FROM backfill_marks
		WHERE account_id=? AND kind=? AND statement_id=? AND from_date=? AND to_date=?`,
		accountID, m.Kind, m.StatementID, formatDate(m.From), formatDate(m.To))
	if err != nil {
		return err
	}
	return mustAffect(res, "no such backfill mark")
}

// BackfillMarks returns the account's marks in the order they were added.
func (l *Ledger) BackfillMarks(accountID string) ([]BackfillMark, error) {
	return queryAll(l.q(), `SELECT kind, statement_id, from_date, to_date FROM backfill_marks
		WHERE account_id=? ORDER BY rowid`, func(s scanner) (m BackfillMark, err error) {
		var from, to string
		if err = s.Scan(&m.Kind, &m.StatementID, &from, &to); err != nil {
			return m, err
		}
		if m.From, err = parseDate(from); err != nil {
			return m, err
		}
		m.To, err = parseDate(to)
		return m, err
	}, accountID)
}

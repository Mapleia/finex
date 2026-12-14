package ledger

import (
	"errors"
	"strings"
)

// Dismissal is a rule suggestion the user hid: its pattern, uppercase, and
// its category. Only that pair is hidden.
type Dismissal struct {
	Pattern, Category string
}

// clean trims d, uppercases its pattern, and refuses a blank field.
func (d Dismissal) clean() (Dismissal, error) {
	d.Pattern = strings.ToUpper(strings.TrimSpace(d.Pattern))
	d.Category = strings.TrimSpace(d.Category)
	if d.Pattern == "" || d.Category == "" {
		return d, errors.New("a dismissed suggestion needs a pattern and a category")
	}
	return d, nil
}

// Dismiss stores d; a repeat is a no-op.
func (l *Ledger) Dismiss(d Dismissal) error {
	d, err := d.clean()
	if err != nil {
		return err
	}
	_, err = l.q().Exec(`INSERT OR IGNORE INTO dismissed_suggestions (pattern, category) VALUES (?, ?)`, d.Pattern, d.Category)
	return err
}

// Undismiss deletes d; an absent pair is a no-op.
func (l *Ledger) Undismiss(d Dismissal) error {
	d, err := d.clean()
	if err != nil {
		return err
	}
	_, err = l.q().Exec(`DELETE FROM dismissed_suggestions WHERE pattern=? AND category=?`, d.Pattern, d.Category)
	return err
}

// Dismissals returns every stored dismissal by pattern, then category. It is
// never nil.
func (l *Ledger) Dismissals() ([]Dismissal, error) {
	ds, err := queryAll(l.q(), `SELECT pattern, category FROM dismissed_suggestions ORDER BY pattern, category`,
		func(s scanner) (d Dismissal, err error) { err = s.Scan(&d.Pattern, &d.Category); return d, err })
	if ds == nil {
		ds = []Dismissal{}
	}
	return ds, err
}

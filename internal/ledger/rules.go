package ledger

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// MatchMode is how a rule's pattern is compared with a description.
type MatchMode string

// The match modes a rule can use.
const (
	Contains MatchMode = "contains" // case-insensitive substring of the description
	Exact    MatchMode = "exact"    // case-insensitive, whole description, surrounding spaces ignored
)

// Matches reports whether description fits pattern under m, ignoring case
// and surrounding spaces. A blank pattern or an unknown mode matches nothing.
func (m MatchMode) Matches(pattern, description string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	description = strings.ToLower(strings.TrimSpace(description))
	if pattern == "" {
		return false
	}
	switch m {
	case Contains:
		return strings.Contains(description, pattern)
	case Exact:
		return description == pattern
	}
	return false
}

// Rule is a stored categorization rule; internal/categorize applies it.
type Rule struct {
	ID       int64
	Mode     MatchMode
	Pattern  string // trimmed, never empty
	Category string // "" = no category
	Labels   []string
}

// AddRule stores r after the existing rules and returns its id. It refuses a
// blank pattern, an unknown mode, a rule that sets neither a category nor a
// label, and a blank label or one containing ','.
func (l *Ledger) AddRule(r Rule) (int64, error) {
	r.Pattern = strings.TrimSpace(r.Pattern)
	r.Category = strings.TrimSpace(r.Category)
	if r.Pattern == "" {
		return 0, errors.New("rule Pattern is empty")
	}
	if r.Mode != Contains && r.Mode != Exact {
		return 0, fmt.Errorf("rule Mode %q is not supported", r.Mode)
	}
	if r.Category == "" && len(r.Labels) == 0 {
		return 0, errors.New("rule sets no Category and no Labels")
	}
	for _, lb := range r.Labels {
		if strings.TrimSpace(lb) == "" || strings.Contains(lb, ",") {
			return 0, fmt.Errorf("rule Labels: %q is blank or contains ','", lb)
		}
	}
	res, err := l.db.Exec(`INSERT INTO rules (mode, pattern, category, labels) VALUES (?, ?, ?, ?)`,
		r.Mode, r.Pattern, r.Category, jsonList(r.Labels))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Rules returns every rule by ID, oldest first.
func (l *Ledger) Rules() ([]Rule, error) {
	rows, err := l.db.Query(`SELECT id, mode, pattern, category, labels FROM rules ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		var r Rule
		var labels string
		if err := rows.Scan(&r.ID, &r.Mode, &r.Pattern, &r.Category, &labels); err != nil {
			return nil, err
		}
		if r.Labels, err = parseList(labels); err != nil {
			return nil, fmt.Errorf("rule %d labels: %w", r.ID, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RemoveRule deletes a rule. An unknown id is an error.
func (l *Ledger) RemoveRule(id int64) error {
	res, err := l.db.Exec(`DELETE FROM rules WHERE id=?`, id)
	if err != nil {
		return err
	}
	return mustAffect(res, fmt.Sprintf("rule %d does not exist", id))
}

// LabelEdit is the full label list to write to one transaction or rule.
type LabelEdit struct {
	ID     int64
	Labels []string
}

// SetLabelsEach writes the labels of each listed transaction and rule
// verbatim and deletes the rules in drop, in one SQL transaction. It changes
// only labels, so exported transactions are allowed and keep their batch. It
// refuses an empty call, an unknown id, and a blank label or one containing
// ','. On a refusal nothing is written.
func (l *Ledger) SetLabelsEach(txns, rules []LabelEdit, drop []int64) error {
	if len(txns)+len(rules)+len(drop) == 0 {
		return errors.New("no label edits given")
	}
	for _, e := range append(slices.Clone(txns), rules...) {
		for _, lb := range e.Labels {
			if strings.TrimSpace(lb) == "" || strings.Contains(lb, ",") {
				return fmt.Errorf("label %q is blank or contains ','", lb)
			}
		}
	}
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range txns {
		res, err := tx.Exec(`UPDATE txns SET labels=? WHERE id=?`, jsonList(e.Labels), e.ID)
		if err != nil {
			return err
		}
		if err := mustAffect(res, fmt.Sprintf("transaction %d does not exist", e.ID)); err != nil {
			return err
		}
	}
	for _, e := range rules {
		res, err := tx.Exec(`UPDATE rules SET labels=? WHERE id=?`, jsonList(e.Labels), e.ID)
		if err != nil {
			return err
		}
		if err := mustAffect(res, fmt.Sprintf("rule %d does not exist", e.ID)); err != nil {
			return err
		}
	}
	for _, id := range drop {
		res, err := tx.Exec(`DELETE FROM rules WHERE id=?`, id)
		if err != nil {
			return err
		}
		if err := mustAffect(res, fmt.Sprintf("rule %d does not exist", id)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Labels returns every label spelling used on a transaction or a rule, with
// the number of uses. It is never nil.
func (l *Ledger) Labels() (map[string]int, error) {
	rows, err := l.db.Query(`SELECT value, COUNT(*) FROM (
		SELECT j.value FROM txns, json_each(txns.labels) j
		UNION ALL
		SELECT j.value FROM rules, json_each(rules.labels) j) GROUP BY value`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		out[name] = n
	}
	return out, rows.Err()
}

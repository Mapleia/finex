package ledger

import (
	"errors"
	"fmt"
	"strings"
)

// MatchMode is how a rule's pattern is compared with a description.
type MatchMode string

// The match modes a rule can use.
const (
	Contains MatchMode = "contains" // case-insensitive substring of the description
	Exact    MatchMode = "exact"    // case-insensitive, whole description, surrounding spaces ignored
)

// Rule gives a category and labels to rows whose description matches Pattern.
type Rule struct {
	ID       int64
	Mode     MatchMode
	Pattern  string   // trimmed, never empty
	Category string   // "" = leave the category alone
	Labels   []string // added to a row's labels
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

// Rules returns every rule by ID, oldest first; the first match wins.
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

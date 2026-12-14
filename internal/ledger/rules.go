package ledger

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"finex/internal/money"
)

// MatchMode is how a rule's pattern is compared with a description.
type MatchMode string

// The match modes a rule can use.
const (
	Contains MatchMode = "contains" // case-insensitive substring of the description
	Exact    MatchMode = "exact"    // case-insensitive, whole description, surrounding spaces ignored
)

// Valid reports whether m is a known mode.
func (m MatchMode) Valid() bool { return m == Contains || m == Exact }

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

// HasLabel reports whether labels holds l, ignoring case.
func HasLabel(labels []string, l string) bool {
	return slices.ContainsFunc(labels, func(h string) bool { return strings.EqualFold(h, l) })
}

// Rule is a stored categorization rule; internal/categorize applies it.
type Rule struct {
	ID       int64
	Mode     MatchMode
	Pattern  string // trimmed, never empty
	Category string // "" = no category
	Labels   []string
	Min, Max *int64 // amount bounds; see AmountIn
}

// maxBound is the largest amount bound, in hundredths (10 trillion units).
// It keeps AmountIn's bound*scale far inside int64.
const maxBound = 1e15

// CheckLabel refuses a label that is blank or contains ",", which Spendee's
// Labels column uses as its separator.
func CheckLabel(l string) error {
	if strings.TrimSpace(l) == "" || strings.Contains(l, ",") {
		return fmt.Errorf("label %q is blank or contains ','", l)
	}
	return nil
}

// CheckRange refuses a negative bound, one above maxBound, or a Min above Max.
func CheckRange(min, max *int64) error {
	if (min != nil && *min < 0) || (max != nil && *max < 0) {
		return errors.New("an amount bound can't be negative; amounts are compared without their sign")
	}
	if (min != nil && *min > maxBound) || (max != nil && *max > maxBound) {
		return errors.New("an amount bound can't be above 10000000000000")
	}
	if min != nil && max != nil && *min > *max {
		return errors.New("the lower amount bound is above the upper one")
	}
	return nil
}

// AmountIn reports whether amount's size is within min and max, inclusive.
// The bounds are hundredths of the currency unit (5000 is 50.00, or 50 yen),
// so one rule fits every currency; decimals is the amount's currency's. A nil
// bound is open.
func AmountIn(min, max *int64, amount money.Minor, decimals int) bool {
	size := int64(amount)
	if size < 0 {
		size = -size
	}
	scale := int64(1)
	for range decimals {
		scale *= 10
	}
	// Compare size/scale with bound/100 without dividing.
	if min != nil && size*100 < *min*scale {
		return false
	}
	return max == nil || size*100 <= *max*scale
}

// AddRule stores r and returns its id. It refuses a blank pattern, an unknown
// mode, a rule that sets neither a category nor a label, a rule that sets
// TransferCategory (pairing alone sets it), and a blank label or one
// containing ','.
func (l *Ledger) AddRule(r Rule) (int64, error) {
	r.Pattern = strings.TrimSpace(r.Pattern)
	r.Category = strings.TrimSpace(r.Category)
	if r.Pattern == "" {
		return 0, errors.New("rule Pattern is empty")
	}
	if !r.Mode.Valid() {
		return 0, fmt.Errorf("rule Mode %q is not supported", r.Mode)
	}
	if r.Category == "" && len(r.Labels) == 0 {
		return 0, errors.New("rule sets no Category and no Labels")
	}
	if r.Category == TransferCategory {
		return 0, fmt.Errorf("%s is set by pairing, not by rules.", TransferCategory)
	}
	for _, lb := range r.Labels {
		if err := CheckLabel(lb); err != nil {
			return 0, fmt.Errorf("rule Labels: %w", err)
		}
	}
	if err := CheckRange(r.Min, r.Max); err != nil {
		return 0, err
	}
	res, err := l.q().Exec(`INSERT INTO rules (mode, pattern, category, labels, min_amount, max_amount) VALUES (?, ?, ?, ?, ?, ?)`,
		r.Mode, r.Pattern, r.Category, jsonList(r.Labels), r.Min, r.Max)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Rules returns every rule in priority order, the order categorize applies
// them in: exact before contains, then the longer pattern, then a rule with an
// amount bound before one without, then the older rule (lower ID). The most
// specific rule comes first, so no hand ordering is needed.
func (l *Ledger) Rules() ([]Rule, error) {
	return queryAll(l.q(), `SELECT id, mode, pattern, category, labels, min_amount, max_amount FROM rules
		ORDER BY mode <> 'exact', length(pattern) DESC, (min_amount IS NULL AND max_amount IS NULL), id`,
		func(s scanner) (Rule, error) { return scanRule(s, true) })
}

// scanRule reads id, mode, pattern, category and labels, the columns every
// schema version has (for migrations), and, with bounds, min_amount and max_amount.
func scanRule(s scanner, bounds bool) (Rule, error) {
	var r Rule
	var labels string
	dst := []any{&r.ID, &r.Mode, &r.Pattern, &r.Category, &labels}
	if bounds {
		dst = append(dst, &r.Min, &r.Max)
	}
	err := s.Scan(dst...)
	if err != nil {
		return r, err
	}
	if r.Labels, err = parseList(labels); err != nil {
		return r, fmt.Errorf("rule %d labels: %w", r.ID, err)
	}
	return r, nil
}

// RemoveRule deletes a rule. An unknown id is an error.
func (l *Ledger) RemoveRule(id int64) error {
	res, err := l.q().Exec(`DELETE FROM rules WHERE id=?`, id)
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
// only labels, so exported transactions are allowed and keep their batch, and
// each row keeps its RuleID: categorize.RemoveLabel, its caller, edits the
// rules alike. It
// refuses an empty call, an unknown id, and a blank label or one containing
// ','. On a refusal nothing is written.
func (l *Ledger) SetLabelsEach(txns, rules []LabelEdit, drop []int64) error {
	if len(txns)+len(rules)+len(drop) == 0 {
		return errors.New("no label edits given")
	}
	for _, e := range append(slices.Clone(txns), rules...) {
		for _, lb := range e.Labels {
			if err := CheckLabel(lb); err != nil {
				return err
			}
		}
	}
	tx, err := l.begin()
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
	return queryMap(l.q(), `SELECT value, COUNT(*) FROM (
		SELECT j.value FROM txns, json_each(txns.labels) j
		UNION ALL
		SELECT j.value FROM rules, json_each(rules.labels) j) GROUP BY value`,
		func(r scanner) (name string, n int, err error) { err = r.Scan(&name, &n); return name, n, err })
}

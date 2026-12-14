// Package categorize searches transactions by description and applies
// categories and labels, directly or through saved rules. Labels compare
// ignoring case; Apply and ApplyRules only add them, RemoveLabel takes one off.
package categorize

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"finex/internal/ledger"
	"finex/internal/money"
)

// Query is a description search, optionally bounded by amount (see
// ledger.AmountIn). Blank Text matches nothing: it is an error.
type Query struct {
	Text     string
	Mode     ledger.MatchMode
	Min, Max *int64
}

// Match is a stored transaction with its account's wallet and currency.
type Match struct {
	Txn              ledger.Txn
	Wallet, Currency string
	Paired           bool // a side of a pair that wasn't refused; Apply won't change it
}

// check refuses a blank text or an unknown mode.
func (q Query) check() error {
	if strings.TrimSpace(q.Text) == "" {
		return errors.New("search text is empty")
	}
	if !q.Mode.Valid() {
		return fmt.Errorf("search mode %q is not supported", q.Mode)
	}
	return ledger.CheckRange(q.Min, q.Max)
}

// inRange reports whether m's amount is within min and max (see
// ledger.AmountIn); with neither bound it always is.
func inRange(min, max *int64, m Match) (bool, error) {
	if min == nil && max == nil {
		return true, nil
	}
	decimals, err := money.DecimalsOf(m.Currency)
	return err == nil && ledger.AmountIn(min, max, m.Txn.Amount, decimals), err
}

// rows returns the transactions of every account that keep accepts, newest first.
func rows(led *ledger.Ledger, keep func(ledger.Txn) bool) ([]Match, error) {
	accounts, err := led.Accounts()
	if err != nil {
		return nil, err
	}
	pairs, err := led.Pairs()
	if err != nil {
		return nil, err
	}
	paired := map[int64]bool{}
	for _, p := range pairs {
		if !p.Refused {
			paired[p.OutID], paired[p.InID] = true, true
		}
	}
	var out []Match
	for _, a := range accounts {
		txns, err := led.Txns(a.ID)
		if err != nil {
			return nil, err
		}
		for _, x := range txns {
			if keep(x) {
				out = append(out, Match{Txn: x, Wallet: a.Wallet, Currency: a.Currency, Paired: paired[x.ID]})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Match) int {
		return cmp.Or(b.Txn.Date.Compare(a.Txn.Date), cmp.Compare(b.Txn.ID, a.Txn.ID))
	})
	return out, nil
}

// Search returns every transaction in every account that q matches, newest
// first, categorized or not.
func Search(led *ledger.Ledger, q Query) ([]Match, error) {
	if err := q.check(); err != nil {
		return nil, err
	}
	all, err := rows(led, func(x ledger.Txn) bool { return q.Mode.Matches(q.Text, x.Description) })
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, m := range all {
		ok, err := inRange(q.Min, q.Max, m)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// queued reports whether x is in the queue: no category, not in an export batch.
func queued(x ledger.Txn) bool { return x.Category == "" && x.BatchID == 0 }

// Queue returns the transactions with no category and no export batch, newest first.
func Queue(led *ledger.Ledger) ([]Match, error) {
	return rows(led, queued)
}

// Change is what Apply writes to each selected row.
type Change struct {
	Category string   // "" keeps each row's category; else must be in the category list
	Labels   []string // added to each row's labels; trimmed, blanks dropped, each once ignoring case; ',' is an error
}

// Result counts what Apply did.
type Result struct {
	Changed, Exported int   // Exported: changed rows that were already in Spendee
	RuleID            int64 // 0 unless the rule was remembered
}

// addLabels returns have followed by the labels of add that it lacks, ignoring case.
func addLabels(have, add []string) []string {
	out := slices.Clone(have)
	for _, l := range add {
		if !ledger.HasLabel(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// clean trims the category and labels of c and checks them against categories.
func (c Change) clean(categories []string) (Change, error) {
	c.Category = strings.TrimSpace(c.Category)
	var labels []string
	for _, l := range c.Labels {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if err := ledger.CheckLabel(l); err != nil {
			return c, err
		}
		labels = addLabels(labels, []string{l})
	}
	c.Labels = labels
	if c.Category != "" && !slices.Contains(categories, c.Category) {
		return c, fmt.Errorf("category %q is not in the category list", c.Category)
	}
	return c, nil
}

// Apply adds c to the rows ids. Each id must be in Search(led, q) now and
// listed once, or nothing is written. Every row it writes becomes manual (no
// RuleID), since the user picked it. With remember it then saves q and c as a
// rule, which later rows get by ApplyRules.
// A label already in use under another spelling is stored in its canonical one.
func Apply(led *ledger.Ledger, q Query, ids []int64, c Change, remember bool) (Result, error) {
	var res Result
	if err := q.check(); err != nil {
		return res, err
	}
	if len(ids) == 0 {
		return res, errors.New("no rows selected")
	}
	categories, err := led.Categories()
	if err != nil {
		return res, err
	}
	if c, err = c.clean(categories); err != nil {
		return res, err
	}
	if c.Category == "" && len(c.Labels) == 0 {
		return res, errors.New("change sets no category and no labels")
	}
	spell, err := spellings(led)
	if err != nil {
		return res, err
	}
	c.Labels = canonical(c.Labels, spell)
	found, err := Search(led, q)
	if err != nil {
		return res, err
	}
	byID := make(map[int64]Match, len(found))
	for _, m := range found {
		byID[m.Txn.ID] = m
	}
	changes := make([]ledger.CategoryChange, 0, len(ids))
	for i, id := range ids {
		m, ok := byID[id]
		if !ok {
			return res, fmt.Errorf("row %d is not in the search results; search again", id)
		}
		if slices.Contains(ids[:i], id) {
			return res, fmt.Errorf("row %d is selected twice", id)
		}
		if m.Paired {
			return res, fmt.Errorf("row %d is paired as a transfer; unpair it on the Transfers screen to change it", id)
		}
		category := cmp.Or(c.Category, m.Txn.Category)
		labels := addLabels(m.Txn.Labels, c.Labels)
		if category != m.Txn.Category || len(labels) != len(m.Txn.Labels) {
			res.Changed++
			if m.Txn.BatchID != 0 {
				res.Exported++
			}
		}
		changes = append(changes, ledger.CategoryChange{ID: id, Category: category, Labels: labels})
	}
	if err := led.SetCategoryEach(changes); err != nil {
		return Result{}, err
	}
	if remember {
		res.RuleID, err = led.AddRule(ledger.Rule{Mode: q.Mode, Pattern: q.Text, Category: c.Category, Labels: c.Labels, Min: q.Min, Max: q.Max})
	}
	return res, err
}

// Row returns the stored transaction with this id; id 0 matches nothing.
func Row(led *ledger.Ledger, id int64) (ledger.Txn, error) {
	found, err := rows(led, func(x ledger.Txn) bool { return id != 0 && x.ID == id })
	if err != nil {
		return ledger.Txn{}, err
	}
	if len(found) != 1 {
		return ledger.Txn{}, fmt.Errorf("transaction %d does not exist", id)
	}
	return found[0].Txn, nil
}

// Edit sets row id's category and its exact label list, by hand: a label left
// out is removed, and category "" leaves the row uncategorized. The category
// must be in the list, unless it is the row's own, kept unchanged. A row in an
// export batch or held in a saved export is refused, since Spendee already has
// it or a saved file must match it. The row becomes manual (no RuleID).
func Edit(led *ledger.Ledger, id int64, category string, labels []string) error {
	x, err := Row(led, id)
	if err != nil {
		return err
	}
	switch {
	case x.BatchID != 0:
		return errors.New("this row is already in Spendee; change it there")
	case x.Held:
		return errors.New("this row is in a saved export; confirm or rebuild that export first")
	}
	categories, err := led.Categories()
	if err != nil {
		return err
	}
	if x.Category != "" && strings.TrimSpace(category) == x.Category {
		categories = append(categories, x.Category)
	}
	c, err := Change{Category: category, Labels: labels}.clean(categories)
	if err != nil {
		return err
	}
	spell, err := spellings(led)
	if err != nil {
		return err
	}
	return led.SetCategoryEach([]ledger.CategoryChange{{ID: id, Category: c.Category, Labels: canonical(c.Labels, spell)}})
}

// matching returns the rules that apply to m, in the order of rules: the
// pattern matches m's description and its amount is within the bounds.
func matching(rules []ledger.Rule, m Match) ([]ledger.Rule, error) {
	var out []ledger.Rule
	for _, r := range rules {
		if !r.Mode.Matches(r.Pattern, m.Txn.Description) {
			continue
		}
		ok, err := inRange(r.Min, r.Max, m)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// pick returns the first of apply, the rules that apply to a row in their
// priority order, whose category is in categories.
func pick(apply []ledger.Rule, categories []string) (ledger.Rule, bool) {
	i := slices.IndexFunc(apply, func(r ledger.Rule) bool { return slices.Contains(categories, r.Category) })
	if i < 0 {
		return ledger.Rule{}, false
	}
	return apply[i], true
}

// ApplyRules re-checks every row the rules may set and returns the ids of the
// rows whose category or labels changed. Those rows are unexported, not held
// (a held row must match its saved file), and either uncategorized or
// categorized by a rule; rows set by hand and pairing's Transfer rows stay. A row's category comes from the first matching rule in
// ledger.Rules' priority order whose category is in the list, and the row
// records that rule's ID; with none, a rule-set row goes back to the queue.
// Labels come from every matching rule, in their canonical spelling (see
// spellings), and are only added: a label an earlier rule gave stays.
// ponytail: rows x rules substring checks on every call; fine for a personal
// ledger, index patterns or check only changed rows if it ever lags.
func ApplyRules(led *ledger.Ledger) ([]int64, error) {
	rules, err := led.Rules()
	if err != nil {
		return nil, err
	}
	categories, err := led.Categories()
	if err != nil {
		return nil, err
	}
	open, err := rows(led, func(x ledger.Txn) bool {
		return !x.Exported() && (x.Category == "" || x.RuleID != 0)
	})
	if err != nil {
		return nil, err
	}
	spell, err := spellings(led)
	if err != nil {
		return nil, err
	}
	var changes []ledger.CategoryChange
	var changed []int64
	for _, m := range open {
		x := m.Txn
		c := ledger.CategoryChange{ID: x.ID, Labels: x.Labels}
		apply, err := matching(rules, m)
		if err != nil {
			return nil, err
		}
		if r, ok := pick(apply, categories); ok {
			c.Category, c.RuleID = r.Category, r.ID
		}
		for _, r := range apply {
			c.Labels = addLabels(c.Labels, canonical(r.Labels, spell))
		}
		moved := c.Category != x.Category || len(c.Labels) != len(x.Labels)
		if moved {
			changed = append(changed, x.ID)
		}
		if moved || c.RuleID != x.RuleID {
			changes = append(changes, c)
		}
	}
	if len(changes) == 0 {
		return nil, nil
	}
	if err := led.SetCategoryEach(changes); err != nil {
		return nil, err
	}
	return changed, nil
}

// Span splits description around the part that matches pattern under mode,
// by the same rules as ledger.MatchMode.Matches, so before+hit+after == description. hit
// keeps the description's own case. ok is false where Matches is false.
func Span(mode ledger.MatchMode, pattern, description string) (before, hit, after string, ok bool) {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if pattern == "" || !mode.Valid() {
		return "", "", "", false
	}
	trimmed := strings.TrimSpace(description)
	lead := len(description) - len(strings.TrimLeftFunc(description, unicode.IsSpace))
	// Lower the text rune by rune, as strings.ToLower does, noting for each
	// lowered byte the original rune it came from.
	var lower strings.Builder
	var from, to []int // original start and end offsets in trimmed, per lowered byte
	for i, r := range trimmed {
		n := lower.Len()
		lower.WriteRune(unicode.ToLower(r))
		_, size := utf8.DecodeRuneInString(trimmed[i:])
		end := i + size
		for ; n < lower.Len(); n++ {
			from, to = append(from, i), append(to, end)
		}
	}
	text := lower.String()
	start := 0
	if mode == ledger.Exact {
		if text != pattern {
			return "", "", "", false
		}
	} else if start = strings.Index(text, pattern); start < 0 {
		return "", "", "", false
	}
	h0, h1 := from[start], to[start+len(pattern)-1]
	return description[:lead+h0], description[lead+h0 : lead+h1], description[lead+h1:], true
}

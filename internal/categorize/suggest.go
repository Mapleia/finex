package categorize

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"finex/internal/ledger"
)

// MinRows is the fewest agreeing rows a suggestion needs.
const MinRows = 3

// MaxSuggestions is the most suggestions Suggest returns.
const MaxSuggestions = 20

// maxRun is the most words in a suggested pattern.
const maxRun = 3

// Kept is a row in another category that an existing rule keeps, since it
// outranks the suggestion: Rule is that rule's pattern, Rows how many.
type Kept struct {
	Rule string
	Rows int
}

// Suggestion is a contains rule the user's categorizing backs: Agree rows
// are in Category, Catch uncategorized rows would get it now, and Kept lists
// the exceptions existing rules keep. Kept is never nil.
type Suggestion struct {
	Pattern, Category string
	Agree, Catch      int
	Kept              []Kept
}

// candidate is a suggestion with the indexes of the rows its pattern matches.
type candidate struct {
	Suggestion
	hits []int // ascending
}

// evidence reports whether x's category may back a suggestion.
func evidence(x ledger.Txn) bool {
	return x.Category != "" && x.Category != ledger.TransferCategory
}

// runs returns every run of 1 to maxRun consecutive words of desc,
// uppercased and joined by one space. A word with no letter is dropped and
// ends the run.
func runs(desc string) []string {
	var out, run []string
	for _, w := range strings.Fields(strings.ToUpper(desc)) {
		if !strings.ContainsFunc(w, unicode.IsLetter) {
			run = run[:0]
			continue
		}
		run = append(run, w)
		for n := 1; n <= min(len(run), maxRun); n++ {
			out = append(out, strings.Join(run[len(run)-n:], " "))
		}
	}
	return out
}

// outranks reports whether r comes before a new unbounded contains rule with
// pattern in ledger.Rules' order: exact first, then the longer pattern, and
// at equal length r is bounded or older.
func outranks(r ledger.Rule, pattern string) bool {
	return r.Mode == ledger.Exact || utf8.RuneCountInString(r.Pattern) >= utf8.RuneCountInString(pattern)
}

// Suggest returns contains rules backed by at least MinRows categorized,
// non-Transfer rows that all share one category, apart from rows an
// outranking rule keeps in another. Patterns are runs of 1 to 3 words of
// those rows' descriptions, counted with ledger.Contains. It drops dismissed
// pairs, a pattern a shorter suggestion with the same category covers, and
// one whose rows the rules already give that category. Most catches come
// first, then most agreeing rows, then A–Z; at most MaxSuggestions. Never nil.
// ponytail: patterns x rows substring checks; fine for a personal ledger,
// index rows by word if it ever lags.
func Suggest(led *ledger.Ledger) ([]Suggestion, error) {
	all, err := rows(led, func(x ledger.Txn) bool { return evidence(x) || (x.Category == "" && x.BatchID == 0) })
	if err != nil {
		return nil, err
	}
	rules, err := led.Rules()
	if err != nil {
		return nil, err
	}
	categories, err := led.Categories()
	if err != nil {
		return nil, err
	}
	dismissed, err := led.Dismissals()
	if err != nil {
		return nil, err
	}
	byID := map[int64]ledger.Rule{}
	for _, r := range rules {
		byID[r.ID] = r
	}
	// Lower each description once; Matches lowers it again cheaply.
	lower := make([]string, len(all))
	patterns := map[string]bool{}
	for i, m := range all {
		lower[i] = strings.ToLower(m.Txn.Description)
		if evidence(m.Txn) {
			for _, p := range runs(m.Txn.Description) {
				patterns[p] = true
			}
		}
	}
	var kept []candidate
	for _, p := range slices.Sorted(maps.Keys(patterns)) {
		if c, ok := judge(p, all, lower, byID); ok && !slices.Contains(dismissed, ledger.Dismissal{Pattern: p, Category: c.Category}) {
			kept = append(kept, c)
		}
	}
	out := []Suggestion{}
	for _, c := range kept {
		if covered(c, kept) {
			continue
		}
		done, err := ruled(c, all, rules, categories)
		if err != nil {
			return nil, err
		}
		if !done {
			out = append(out, c.Suggestion)
		}
	}
	slices.SortFunc(out, func(a, b Suggestion) int {
		return cmp.Or(cmp.Compare(b.Catch, a.Catch), cmp.Compare(b.Agree, a.Agree), strings.Compare(a.Pattern, b.Pattern))
	})
	return out[:min(len(out), MaxSuggestions)], nil
}

// judge counts the rows pattern p matches and returns it as a candidate when
// at least MinRows evidence rows agree on one category and every other
// evidence row it matches is kept by an outranking rule (see outranks).
func judge(p string, all []Match, lower []string, byID map[int64]ledger.Rule) (candidate, bool) {
	c := candidate{Suggestion: Suggestion{Pattern: p, Kept: []Kept{}}}
	lp := strings.ToLower(p)
	free := ""                // the category of the rows no outranking rule set
	count := map[string]int{} // evidence rows per category
	for i := range all {
		if !ledger.Contains.Matches(lp, lower[i]) {
			continue
		}
		c.hits = append(c.hits, i)
		x := all[i].Txn
		if !evidence(x) {
			c.Catch++ // only queue rows are left
			continue
		}
		count[x.Category]++
		if r, ok := byID[x.RuleID]; x.RuleID != 0 && ok && outranks(r, p) {
			continue
		}
		if free != "" && free != x.Category {
			return c, false
		}
		free = x.Category
	}
	c.Category = free
	if free == "" { // every row is kept by a rule: take the largest category
		for _, cat := range slices.Sorted(maps.Keys(count)) {
			if count[cat] > count[c.Category] {
				c.Category = cat
			}
		}
	}
	if c.Agree = count[c.Category]; c.Agree < MinRows {
		return c, false
	}
	byRule := map[string]int{}
	for _, i := range c.hits {
		if x := all[i].Txn; evidence(x) && x.Category != c.Category {
			byRule[byID[x.RuleID].Pattern]++
		}
	}
	for _, r := range slices.Sorted(maps.Keys(byRule)) {
		c.Kept = append(c.Kept, Kept{Rule: r, Rows: byRule[r]})
	}
	return c, true
}

// covered reports whether a shorter candidate in kept, with c's category,
// matches every row c matches.
func covered(c candidate, kept []candidate) bool {
	n := utf8.RuneCountInString(c.Pattern)
	return slices.ContainsFunc(kept, func(o candidate) bool {
		return o.Category == c.Category && utf8.RuneCountInString(o.Pattern) < n &&
			!slices.ContainsFunc(c.hits, func(i int) bool { _, ok := slices.BinarySearch(o.hits, i); return !ok })
	})
}

// ruled reports whether the existing rules already give c's category to
// every row c matches, apart from its kept exceptions.
func ruled(c candidate, all []Match, rules []ledger.Rule, categories []string) (bool, error) {
	for _, i := range c.hits {
		m := all[i]
		if evidence(m.Txn) && m.Txn.Category != c.Category {
			continue // a kept exception
		}
		cat, err := winner(rules, categories, m)
		if err != nil || cat != c.Category {
			return false, err
		}
	}
	return true, nil
}

// winner returns the category ApplyRules would give m under rules: that of
// the first matching rule whose category is in categories, or "".
func winner(rules []ledger.Rule, categories []string, m Match) (string, error) {
	apply, err := matching(rules, m)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(apply, func(r ledger.Rule) bool { return slices.Contains(categories, r.Category) })
	if i < 0 {
		return "", nil
	}
	return apply[i].Category, nil
}

// decides reports whether removing rules[i] would change the category the
// rules give any stored row in all.
func decides(rules []ledger.Rule, i int, categories []string, all []Match) (bool, error) {
	without := slices.Delete(slices.Clone(rules), i, i+1)
	for _, m := range all {
		if !rules[i].Mode.Matches(rules[i].Pattern, m.Txn.Description) {
			continue
		}
		with, err := winner(rules, categories, m)
		if err != nil {
			return false, err
		}
		cat, err := winner(without, categories, m)
		if err != nil {
			return false, err
		}
		if cat != with {
			return true, nil
		}
	}
	return false, nil
}

// Redundant returns the rules older than rule ruleID that it makes
// redundant: each has its category, only labels it has (ignoring case), no
// amount bound, a pattern containing its pattern (ignoring case), so the
// new rule matches every row the older one does, and no stored row would
// change category without it (see decides). A rule that is exact or
// bounded, or an unknown id, gives none. Id 0 is an error. Never nil.
func Redundant(led *ledger.Ledger, ruleID int64) ([]ledger.Rule, error) {
	_, out, err := redundant(led, ruleID)
	return out, err
}

// redundant is Redundant that also returns rule ruleID; its ID is 0 when
// there is none.
func redundant(led *ledger.Ledger, ruleID int64) (ledger.Rule, []ledger.Rule, error) {
	out := []ledger.Rule{}
	if ruleID == 0 {
		return ledger.Rule{}, out, errors.New("no rule given")
	}
	rules, err := led.Rules()
	if err != nil {
		return ledger.Rule{}, out, err
	}
	i := slices.IndexFunc(rules, func(r ledger.Rule) bool { return r.ID == ruleID })
	if i < 0 {
		return ledger.Rule{}, out, nil
	}
	n := rules[i]
	if n.Mode != ledger.Contains || n.Min != nil || n.Max != nil {
		return n, out, nil
	}
	categories, err := led.Categories()
	if err != nil {
		return n, out, err
	}
	all, err := rows(led, func(ledger.Txn) bool { return true })
	if err != nil {
		return n, out, err
	}
	for j, r := range rules {
		lacks := func(l string) bool { return !ledger.HasLabel(n.Labels, l) }
		if r.ID >= n.ID || r.Category != n.Category || r.Min != nil || r.Max != nil ||
			slices.ContainsFunc(r.Labels, lacks) || !ledger.Contains.Matches(n.Pattern, r.Pattern) {
			continue
		}
		decided, err := decides(rules, j, categories, all)
		if err != nil {
			return n, out, err
		}
		if !decided {
			out = append(out, r)
		}
	}
	return n, out, nil
}

// RemoveRedundant removes the rules ids, each of which must be in
// Redundant(led, ruleID) now and listed once; otherwise it removes nothing.
// The caller re-runs the rules in the same transaction.
func RemoveRedundant(led *ledger.Ledger, ruleID int64, ids []int64) error {
	if len(ids) == 0 {
		return errors.New("no rules selected")
	}
	n, red, err := redundant(led, ruleID)
	if err != nil {
		return err
	}
	if n.ID == 0 {
		return fmt.Errorf("rule %d does not exist", ruleID)
	}
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return fmt.Errorf("rule %d is selected twice", id)
		}
		if !slices.ContainsFunc(red, func(r ledger.Rule) bool { return r.ID == id }) {
			return fmt.Errorf("rule %d is not covered by %q now; look again", id, n.Pattern)
		}
	}
	for _, id := range ids {
		if err := led.RemoveRule(id); err != nil {
			return err
		}
	}
	return nil
}

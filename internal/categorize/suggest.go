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
// pairs, a category not in the list, a pattern a shorter suggestion with the same category covers, and
// one whose rows the rules already give that category. Of candidates catching
// exactly the same rows, only the longest pattern stays. Most catches come
// first, then most agreeing rows, then A–Z; at most MaxSuggestions. Never nil.
// ponytail: each pattern is checked against the rows that contain its first
// word; fine for a personal ledger.
func Suggest(led *ledger.Ledger) ([]Suggestion, error) {
	all, err := rows(led, func(x ledger.Txn) bool { return evidence(x) || queued(x) })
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
	win := make([]ledger.Rule, len(all)) // the rule ApplyRules would pick for each row
	for i, m := range all {
		apply, err := matching(rules, m)
		if err != nil {
			return nil, err
		}
		win[i], _ = pick(apply, categories)
	}
	// Lower each description once; ledger.Contains matches lowercased text.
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
	with := wordRows(lower)
	var word string // first word of the last pattern; patterns sort by it
	var near []int
	for _, p := range slices.Sorted(maps.Keys(patterns)) {
		if w, _, _ := strings.Cut(strings.ToLower(p), " "); w != word {
			word, near = w, with(w)
		}
		c, ok := judge(p, all, lower, near, win)
		if ok && slices.Contains(categories, c.Category) && !slices.Contains(dismissed, ledger.Dismissal{Pattern: p, Category: c.Category}) {
			kept = append(kept, c)
		}
	}
	out := []Suggestion{}
	for _, c := range kept {
		if covered(c, kept) {
			continue
		}
		if !ruled(c, all, win) {
			out = append(out, c.Suggestion)
		}
	}
	slices.SortFunc(out, func(a, b Suggestion) int {
		return cmp.Or(cmp.Compare(b.Catch, a.Catch), cmp.Compare(b.Agree, a.Agree), strings.Compare(a.Pattern, b.Pattern))
	})
	return out[:min(len(out), MaxSuggestions)], nil
}

// wordRows returns a function that finds the ascending indexes of the rows of
// lower whose text contains a word. A word has no space, so a match lies in
// one space-separated token; the tokens are searched once, joined in one
// string, instead of every row.
func wordRows(lower []string) func(word string) []int {
	byToken := map[string][]int{}
	for i, d := range lower {
		for _, tok := range strings.Fields(d) {
			if r := byToken[tok]; len(r) == 0 || r[len(r)-1] != i {
				byToken[tok] = append(r, i)
			}
		}
	}
	tokens := slices.Sorted(maps.Keys(byToken))
	starts := make([]int, len(tokens))
	var sb strings.Builder
	for i, tok := range tokens {
		starts[i] = sb.Len()
		sb.WriteString(tok + " ")
	}
	corpus := sb.String()
	return func(word string) []int {
		var out []int
		for pos := 0; word != "" && pos < len(corpus); {
			j := strings.Index(corpus[pos:], word)
			if j < 0 {
				break
			}
			k, found := slices.BinarySearch(starts, pos+j)
			if !found {
				k-- // the token that starts before the match
			}
			out = append(out, byToken[tokens[k]]...)
			pos = starts[k] + len(tokens[k]) + 1
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
}

// judge counts the rows pattern p matches among near, the rows that contain
// its first word, and returns it as a candidate when at least MinRows
// evidence rows agree on one category and every other evidence row it matches
// is kept: win[i], the rule the rules give row i, outranks p (see outranks)
// and gives the row its category.
func judge(p string, all []Match, lower []string, near []int, win []ledger.Rule) (candidate, bool) {
	c := candidate{Suggestion: Suggestion{Pattern: p, Kept: []Kept{}}}
	lp := strings.ToLower(p)
	free := ""                // the category of the rows no outranking rule set
	count := map[string]int{} // evidence rows per category
	for _, i := range near {
		if !strings.Contains(lower[i], lp) { // what ledger.Contains.Matches does, minus the lowering
			continue
		}
		c.hits = append(c.hits, i)
		x := all[i].Txn
		if !evidence(x) {
			c.Catch++ // only queue rows are left
			continue
		}
		count[x.Category]++
		if win[i].Category == x.Category && outranks(win[i], p) { // no rule: category ""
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
			byRule[win[i].Pattern]++
		}
	}
	for _, r := range slices.Sorted(maps.Keys(byRule)) {
		c.Kept = append(c.Kept, Kept{Rule: r, Rows: byRule[r]})
	}
	return c, true
}

// covered reports whether a candidate in kept with c's category hides c: a
// shorter pattern that matches every row c matches and more, or a longer one
// that matches exactly the rows c does.
func covered(c candidate, kept []candidate) bool {
	n := utf8.RuneCountInString(c.Pattern)
	return slices.ContainsFunc(kept, func(o candidate) bool {
		m := utf8.RuneCountInString(o.Pattern)
		if o.Category != c.Category || m == n {
			return false
		}
		if m > n {
			return slices.Equal(o.hits, c.hits)
		}
		return len(o.hits) > len(c.hits) &&
			!slices.ContainsFunc(c.hits, func(i int) bool { _, ok := slices.BinarySearch(o.hits, i); return !ok })
	})
}

// ruled reports whether win, the rule each row gets, already gives c's
// category to every row c matches, apart from its kept exceptions.
func ruled(c candidate, all []Match, win []ledger.Rule) bool {
	return !slices.ContainsFunc(c.hits, func(i int) bool {
		x := all[i].Txn
		return win[i].Category != c.Category && !(evidence(x) && x.Category != c.Category)
	})
}

// winner returns the category ApplyRules would give m under rules: that of
// the first matching rule whose category is in categories, or "".
func winner(rules []ledger.Rule, categories []string, m Match) (string, error) {
	apply, err := matching(rules, m)
	if err != nil {
		return "", err
	}
	r, _ := pick(apply, categories) // no rule: the zero Rule, category ""
	return r.Category, nil
}

// cover is what judging rule n's redundant older rules needs: the
// candidates that pass the per-rule conditions, and the rules, categories and
// stored rows to test their removal on.
type cover struct {
	n          ledger.Rule
	candidates []ledger.Rule
	rules      []ledger.Rule
	categories []string
	all        []Match
}

// decides reports whether removing every rule in drop together would change
// the category the rules give any stored row.
func (c cover) decides(drop []ledger.Rule) (bool, error) {
	dropped := func(r ledger.Rule) bool {
		return slices.ContainsFunc(drop, func(d ledger.Rule) bool { return d.ID == r.ID })
	}
	without := slices.DeleteFunc(slices.Clone(c.rules), dropped)
	for _, m := range c.all {
		if !slices.ContainsFunc(drop, func(r ledger.Rule) bool { return r.Mode.Matches(r.Pattern, m.Txn.Description) }) {
			continue
		}
		with, err := winner(c.rules, c.categories, m)
		if err != nil {
			return false, err
		}
		cat, err := winner(without, c.categories, m)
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
// redundant and that can all be removed together: each has its category,
// only labels it has (ignoring case), no amount bound, a pattern containing
// its pattern (ignoring case), so the new rule matches every row the older
// one does, and removing the listed set changes no stored row's category
// (see cover.decides). A rule joins the list in priority order only if the
// set stays safe. A rule that is exact or bounded, or an unknown id, gives
// none. Id 0 is an error. Never nil.
func Redundant(led *ledger.Ledger, ruleID int64) ([]ledger.Rule, error) {
	out := []ledger.Rule{}
	cv, err := redundant(led, ruleID)
	if err != nil {
		return out, err
	}
	for _, r := range cv.candidates {
		decided, err := cv.decides(append(slices.Clip(out), r))
		if err != nil {
			return []ledger.Rule{}, err
		}
		if !decided {
			out = append(out, r)
		}
	}
	return out, nil
}

// redundant returns rule ruleID and the older rules that pass Redundant's
// per-rule conditions; n.ID is 0 when there is no such rule.
func redundant(led *ledger.Ledger, ruleID int64) (cover, error) {
	var cv cover
	if ruleID == 0 {
		return cv, errors.New("no rule given")
	}
	var err error
	if cv.rules, err = led.Rules(); err != nil {
		return cv, err
	}
	i := slices.IndexFunc(cv.rules, func(r ledger.Rule) bool { return r.ID == ruleID })
	if i < 0 {
		return cv, nil
	}
	n := cv.rules[i]
	cv.n = n
	if n.Mode != ledger.Contains || n.Min != nil || n.Max != nil {
		return cv, nil
	}
	if cv.categories, err = led.Categories(); err != nil {
		return cv, err
	}
	if cv.all, err = rows(led, func(ledger.Txn) bool { return true }); err != nil {
		return cv, err
	}
	lacks := func(l string) bool { return !ledger.HasLabel(n.Labels, l) }
	for _, r := range cv.rules {
		if r.ID < n.ID && r.Category == n.Category && r.Min == nil && r.Max == nil &&
			!slices.ContainsFunc(r.Labels, lacks) && ledger.Contains.Matches(n.Pattern, r.Pattern) {
			cv.candidates = append(cv.candidates, r)
		}
	}
	return cv, nil
}

// RemoveRedundant removes the rules ids, each listed once and passing
// Redundant's per-rule conditions now, and only if removing them together
// changes no stored row's category; otherwise it removes nothing. The caller
// re-runs the rules in the same transaction.
func RemoveRedundant(led *ledger.Ledger, ruleID int64, ids []int64) error {
	if len(ids) == 0 {
		return errors.New("no rules selected")
	}
	cv, err := redundant(led, ruleID)
	if err != nil {
		return err
	}
	if cv.n.ID == 0 {
		return fmt.Errorf("rule %d does not exist", ruleID)
	}
	drop := make([]ledger.Rule, 0, len(ids))
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return fmt.Errorf("rule %d is selected twice", id)
		}
		j := slices.IndexFunc(cv.candidates, func(r ledger.Rule) bool { return r.ID == id })
		if j < 0 {
			return fmt.Errorf("rule %d is not covered by %q now; look again", id, cv.n.Pattern)
		}
		drop = append(drop, cv.candidates[j])
	}
	decided, err := cv.decides(drop)
	if err != nil {
		return err
	}
	if decided {
		return errors.New("removing these rules together would change a row's category; look again")
	}
	for _, id := range ids {
		if err := led.RemoveRule(id); err != nil {
			return err
		}
	}
	return nil
}

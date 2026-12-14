package categorize

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
)

const food = "Food & Drinks"

// suggestSetup is setup with the categories these tests use.
func suggestSetup(t testing.TB) *ledger.Ledger {
	t.Helper()
	led := setup(t, time.Time{})
	addCategories(t, led, food, "Health", "Groceries")
	return led
}

// storeAs stores rows with descs and sets each to category by hand.
func storeAs(t *testing.T, led *ledger.Ledger, category string, descs ...string) {
	t.Helper()
	for _, id := range storeRows(t, led, descs...) {
		ledgertest.SetCategory(t, led, id, category)
	}
}

func mustSuggest(t *testing.T, led *ledger.Ledger) []Suggestion {
	t.Helper()
	ss, err := Suggest(led)
	if err != nil {
		t.Fatal(err)
	}
	if ss == nil {
		t.Fatal("Suggest returned nil")
	}
	return ss
}

// patterns returns each suggestion's pattern.
func patterns(ss []Suggestion) []string {
	out := []string{}
	for _, s := range ss {
		out = append(out, s.Pattern)
	}
	return out
}

// TestSuggestFindsSharedWord is the spec's worked example: only COFFEE has
// 3 rows, all in one category.
func TestSuggestFindsSharedWord(t *testing.T) {
	led := suggestSetup(t)
	storeAs(t, led, food, "SAMPLE COFFEE #12 TORONTO", "SAMPLE COFFEE #40 OTTAWA", "MAPLE COFFEE BAR TORONTO")
	storeAs(t, led, "Health", "SAMPLE PHARMACY TORONTO")
	storeRows(t, led, "SAMPLE COFFEE #7 TORONTO")
	want := []Suggestion{{Pattern: "COFFEE", Category: food, Agree: 3, Catch: 1, Kept: []Kept{}}}
	if got := mustSuggest(t, led); !reflect.DeepEqual(got, want) {
		t.Errorf("Suggest = %+v, want %+v", got, want)
	}
}

// TestSuggestCountsWithRealMatcher: a run counts only the rows
// ledger.Contains matches, so double spaces and hyphens don't count.
func TestSuggestCountsWithRealMatcher(t *testing.T) {
	led := suggestSetup(t)
	storeAs(t, led, food, "SAMPLE COFFEE", "SAMPLE COFFEE", "SAMPLE  COFFEE", "SAMPLE-COFFEE")
	got := map[string]int{}
	for _, s := range mustSuggest(t, led) {
		got[s.Pattern] = s.Agree
	}
	if _, ok := got["SAMPLE COFFEE"]; ok || got["COFFEE"] != 4 {
		t.Errorf("Agree by pattern = %v; want COFFEE 4 and no SAMPLE COFFEE", got)
	}
}

// TestSuggestExceptions: a row in another category is a kept exception only
// when an outranking rule matches it and gives it that category, whether the
// rule or Apply with Remember set it. A row set by hand, or by a rule COFFEE
// would outrank, blocks the word.
func TestSuggestExceptions(t *testing.T) {
	beans := ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE COFFEE BEANS", Category: "Groceries"}
	kept := []Suggestion{{Pattern: "COFFEE", Category: food, Agree: 3, Kept: []Kept{{"SAMPLE COFFEE BEANS", 1}}}}
	cases := map[string]struct {
		build func(*testing.T, *ledger.Ledger)
		want  []Suggestion
	}{
		"by rule": {func(t *testing.T, led *ledger.Ledger) {
			storeRows(t, led, "SAMPLE COFFEE BEANS")
			addRules(t, led, beans)
			if _, err := ApplyRules(led); err != nil {
				t.Fatal(err)
			}
		}, kept},
		"by remember": {func(t *testing.T, led *ledger.Ledger) {
			ids := storeRows(t, led, "SAMPLE COFFEE BEANS")
			mustApply(t, led, Query{Text: beans.Pattern, Mode: ledger.Contains}, ids, Change{Category: "Groceries"}, true)
		}, kept},
		"by hand": {func(t *testing.T, led *ledger.Ledger) {
			storeAs(t, led, "Groceries", "SAMPLE COFFEE BEANS")
		}, []Suggestion{}},
		"by shorter rule": {func(t *testing.T, led *ledger.Ledger) {
			storeRows(t, led, "SAMPLE COFFEE BEANS")
			addRules(t, led, ledger.Rule{Mode: ledger.Contains, Pattern: "BEANS", Category: "Groceries"})
			if _, err := ApplyRules(led); err != nil {
				t.Fatal(err)
			}
		}, []Suggestion{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			led := suggestSetup(t)
			storeAs(t, led, food, "MAPLE COFFEE", "JOE COFFEE", "SAMPLE COFFEE")
			tc.build(t, led)
			if got := mustSuggest(t, led); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Suggest = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestSuggestNeedsEvidence: no suggestion without 3 agreeing categorized,
// non-Transfer rows that a rule doesn't already cover.
func TestSuggestNeedsEvidence(t *testing.T) {
	coffees := []string{"MAPLE COFFEE", "JOE COFFEE", "SAMPLE COFFEE"}
	cases := map[string]func(*testing.T, *ledger.Ledger){
		"two rows":      func(t *testing.T, led *ledger.Ledger) { storeAs(t, led, food, coffees[:2]...) },
		"uncategorized": func(t *testing.T, led *ledger.Ledger) { storeRows(t, led, coffees...) },
		"transfer": func(t *testing.T, led *ledger.Ledger) {
			addCategories(t, led, ledger.TransferCategory)
			storeAs(t, led, ledger.TransferCategory, coffees...)
		},
		"category not in the list": func(t *testing.T, led *ledger.Ledger) { storeAs(t, led, "Travel", coffees...) },
		"covered by a rule": func(t *testing.T, led *ledger.Ledger) {
			storeAs(t, led, food, coffees...)
			addRules(t, led, ledger.Rule{Mode: ledger.Contains, Pattern: "coffee", Category: food})
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			led := suggestSetup(t)
			build(t, led)
			if got := mustSuggest(t, led); len(got) != 0 {
				t.Errorf("Suggest = %+v, want none", got)
			}
		})
	}
}

// TestSuggestAfterDismiss: the shorter COFFEE hides SAMPLE COFFEE until
// COFFEE is dismissed.
func TestSuggestAfterDismiss(t *testing.T) {
	led := suggestSetup(t)
	storeAs(t, led, food, "SAMPLE COFFEE", "SAMPLE COFFEE", "SAMPLE COFFEE", "MAPLE COFFEE")
	storeAs(t, led, "Health", "SAMPLE PHARMACY") // keeps SAMPLE alone out
	check := func(want ...string) {
		t.Helper()
		if got := patterns(mustSuggest(t, led)); !reflect.DeepEqual(got, want) {
			t.Errorf("patterns = %q, want %q", got, want)
		}
	}
	check("COFFEE")
	d := ledger.Dismissal{Pattern: "coffee", Category: food}
	if err := led.Dismiss(d); err != nil {
		t.Fatal(err)
	}
	check("SAMPLE COFFEE")
	if err := led.Undismiss(d); err != nil {
		t.Fatal(err)
	}
	check("COFFEE")
}

// TestSuggestOrderAndCap: most catches first, then most agreeing rows, then
// A–Z, at most MaxSuggestions.
func TestSuggestOrderAndCap(t *testing.T) {
	led := suggestSetup(t)
	var descs, want []string
	for i := range MaxSuggestions + 2 {
		w := fmt.Sprintf("SHOP%c", 'A'+i)
		descs = append(descs, w, w, w)
		want = append(want, w)
	}
	last, prev := want[len(want)-1], want[len(want)-2]
	storeAs(t, led, food, append(descs, prev)...) // prev: 4 agree
	storeRows(t, led, last)                       // last: catches 1
	want = append([]string{last, prev}, want[:MaxSuggestions-2]...)
	if got := patterns(mustSuggest(t, led)); !reflect.DeepEqual(got, want) {
		t.Errorf("patterns = %q, want %q", got, want)
	}
}

// coffeeRules stores the rules TestRedundant and
// TestRemoveRedundantRefusesStale share, then COFFEE → Food & Drinks with
// label Cafe, and returns the ids by name.
func coffeeRules(t *testing.T, led *ledger.Ledger) map[string]int64 {
	t.Helper()
	ten := int64(1000)
	named := []struct {
		name string
		r    ledger.Rule
	}{
		{"same", ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE COFFEE", Category: food, Labels: []string{"cafe"}}},
		{"other label", ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE COFFEE", Category: food, Labels: []string{"Other"}}},
		{"bounded", ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE COFFEE", Category: food, Min: &ten}},
		{"other category", ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE COFFEE", Category: "Groceries"}},
		{"exact", ledger.Rule{Mode: ledger.Exact, Pattern: "SAMPLE COFFEE BAR", Category: food}},
		{"new", ledger.Rule{Mode: ledger.Contains, Pattern: "COFFEE", Category: food, Labels: []string{"Cafe"}}},
		{"newer", ledger.Rule{Mode: ledger.Contains, Pattern: "MAPLE COFFEE", Category: food}},
	}
	ids := map[string]int64{}
	for _, n := range named {
		ids[n.name] = addRules(t, led, n.r)[0]
	}
	return ids
}

func ruleIDs(rs []ledger.Rule) []int64 {
	out := []int64{}
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

// TestRedundant: an older rule is redundant under the new contains rule only
// with the same category, labels it has, no bound, and its pattern.
func TestRedundant(t *testing.T) {
	led := suggestSetup(t)
	ids := coffeeRules(t, led)
	got, err := Redundant(led, ids["new"])
	if want := []int64{ids["exact"], ids["same"]}; err != nil || !reflect.DeepEqual(ruleIDs(got), want) {
		t.Errorf("Redundant = %v, %v; want %v", ruleIDs(got), err, want)
	}
	for _, id := range []int64{ids["exact"], 999} {
		if got, err := Redundant(led, id); err != nil || got == nil || len(got) != 0 {
			t.Errorf("Redundant(%d) = %v, %v; want empty", id, got, err)
		}
	}
	if _, err := Redundant(led, 0); err == nil {
		t.Error("Redundant(0) = nil error")
	}
}

// TestRedundantKeepsRuleThatDecidesARow: without the older SAMPLE COFFEE,
// COFFEE BAR would win a stored row and move it to Groceries, so the older
// rule isn't redundant and RemoveRedundant refuses it.
func TestRedundantKeepsRuleThatDecidesARow(t *testing.T) {
	led := suggestSetup(t)
	storeRows(t, led, "SAMPLE COFFEE BAR")
	ids := addRules(t, led,
		ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE COFFEE", Category: food},
		ledger.Rule{Mode: ledger.Contains, Pattern: "COFFEE BAR", Category: "Groceries"},
		ledger.Rule{Mode: ledger.Contains, Pattern: "COFFEE", Category: food})
	if got, err := Redundant(led, ids[2]); err != nil || len(got) != 0 {
		t.Errorf("Redundant = %v, %v; want none", ruleIDs(got), err)
	}
	if err := RemoveRedundant(led, ids[2], ids[:1]); err == nil {
		t.Error("RemoveRedundant = nil, want a refusal")
	}
}

// TestRemoveRedundantJointly: SAMPLE COFFEE BAR and SAMPLE COFFEE each back
// the other up, but without both E COFFEE wins the row and moves it to
// Groceries. Redundant lists at most one, removing both is refused, and
// removing what it lists leaves the row in Food.
func TestRemoveRedundantJointly(t *testing.T) {
	led := suggestSetup(t)
	row := storeRows(t, led, "SAMPLE COFFEE BAR")[0]
	ids := addRules(t, led,
		ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE COFFEE BAR", Category: food},
		ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE COFFEE", Category: food},
		ledger.Rule{Mode: ledger.Contains, Pattern: "E COFFEE", Category: "Groceries"},
		ledger.Rule{Mode: ledger.Contains, Pattern: "COFFEE", Category: food})
	if _, err := ApplyRules(led); err != nil {
		t.Fatal(err)
	}
	before, _ := led.Rules()
	if err := RemoveRedundant(led, ids[3], ids[:2]); err == nil {
		t.Error("RemoveRedundant of both = nil, want a refusal")
	}
	if after, _ := led.Rules(); !reflect.DeepEqual(after, before) {
		t.Errorf("rules changed by a refused removal: %v", ruleIDs(after))
	}
	listed, err := Redundant(led, ids[3])
	if err != nil || len(listed) != 1 {
		t.Fatalf("Redundant = %v, %v; want one of the two", ruleIDs(listed), err)
	}
	if err := RemoveRedundant(led, ids[3], ruleIDs(listed)); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyRules(led); err != nil {
		t.Fatal(err)
	}
	if x, err := Row(led, row); err != nil || x.Category != food {
		t.Errorf("row after removal = %q, %v; want %q", x.Category, err, food)
	}
}

// TestRemoveRedundantRefusesStale: only ids Redundant lists now are removed;
// anything else refuses the whole call. A rule that gained an amount bound is
// not tested: rules can't be edited to gain one.
func TestRemoveRedundantRefusesStale(t *testing.T) {
	led := suggestSetup(t)
	ids := coffeeRules(t, led)
	before, err := led.Rules()
	if err != nil {
		t.Fatal(err)
	}
	for i, bad := range [][]int64{{ids["other category"]}, {ids["new"]}, nil, {ids["same"], ids["same"]}} {
		err := RemoveRedundant(led, ids["new"], bad)
		if after, _ := led.Rules(); err == nil || !reflect.DeepEqual(after, before) {
			t.Errorf("RemoveRedundant(%v) = %v; want an error and rules unchanged", bad, err)
		}
		if i < 2 && !strings.Contains(fmt.Sprint(err), "COFFEE") {
			t.Errorf("error %q doesn't name the rule", err)
		}
	}
	if err := RemoveRedundant(led, ids["new"], []int64{ids["same"]}); err != nil {
		t.Fatal(err)
	}
	after, _ := led.Rules()
	if len(after) != len(before)-1 || slices.Contains(ruleIDs(after), ids["same"]) {
		t.Errorf("rules after removal = %v", ruleIDs(after))
	}

	// A rule listed as redundant is refused once its labels change.
	listed, err := Redundant(led, ids["new"])
	if err != nil || !slices.Contains(ruleIDs(listed), ids["exact"]) {
		t.Fatalf("Redundant = %v, %v; want it to list the exact rule", ruleIDs(listed), err)
	}
	if err := led.SetLabelsEach(nil, []ledger.LabelEdit{{ID: ids["exact"], Labels: []string{"Other"}}}, nil); err != nil {
		t.Fatal(err)
	}
	before, _ = led.Rules()
	if err := RemoveRedundant(led, ids["new"], []int64{ids["exact"]}); err == nil {
		t.Error("RemoveRedundant of a rule whose labels changed = nil, want a refusal")
	}
	if after, _ := led.Rules(); !reflect.DeepEqual(after, before) {
		t.Errorf("rules changed by a refused removal: %v", ruleIDs(after))
	}
}

// TestRuns: runs of 1 to 3 words; a word with no letter ends a run; a word
// with letters stays whole.
func TestRuns(t *testing.T) {
	for desc, want := range map[string][]string{
		"SAMPLE COFFEE 12 BAR":  {"SAMPLE", "COFFEE", "SAMPLE COFFEE", "BAR"},
		"7-eleven #4 a1":        {"7-ELEVEN", "A1"},
		"a b c d":               {"A", "B", "A B", "C", "B C", "A B C", "D", "C D", "B C D"},
		"  12/03  0423 #12  ":   {},
		"sample  coffee":        {"SAMPLE", "COFFEE", "SAMPLE COFFEE"},
		"coffee 12 coffee 5 x1": {"COFFEE", "COFFEE", "X1"},
	} {
		if got := runs(desc); !slices.Equal(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Errorf("runs(%q) = %q, want %q", desc, got, want)
		}
	}
}

// TestSuggestPartialWordsAndTransfer: a pattern also counts rows where it is
// only part of a word, and a Transfer row that contains it is no evidence
// against it.
func TestSuggestPartialWordsAndTransfer(t *testing.T) {
	led := suggestSetup(t)
	addCategories(t, led, ledger.TransferCategory)
	storeAs(t, led, food, "MAPLE COFFEE", "JOE COFFEEHOUSE", "SAMPLE ICOFFEE")
	storeAs(t, led, ledger.TransferCategory, "SAMPLE COFFEE TRANSFER")
	want := []Suggestion{{Pattern: "COFFEE", Category: food, Agree: 3, Kept: []Kept{}}}
	if got := mustSuggest(t, led); !reflect.DeepEqual(got, want) {
		t.Errorf("Suggest = %+v, want %+v", got, want)
	}
}

// TestSuggestIdenticalRowsKeepLongest: TIM, HORTONS and TIM HORTONS catch the
// same rows, so only the longest shows.
func TestSuggestIdenticalRowsKeepLongest(t *testing.T) {
	led := suggestSetup(t)
	storeAs(t, led, food, "TIM HORTONS", "TIM HORTONS", "TIM HORTONS")
	if got, want := patterns(mustSuggest(t, led)), []string{"TIM HORTONS"}; !reflect.DeepEqual(got, want) {
		t.Errorf("patterns = %q, want %q", got, want)
	}
}

// BenchmarkSuggest times Suggest on 5,000 categorized and 500 queued rows of
// 3 to 5 words over about 200 merchants. Most rows end in a unique reference
// word, so the ledger has the many distinct runs a real one does.
func BenchmarkSuggest(b *testing.B) {
	led := suggestSetup(b)
	cities := []string{"TORONTO", "OTTAWA", "MONTREAL", "CALGARY", "HALIFAX"}
	kinds := []string{"PURCHASE", "ONLINE", "STORE", "PAYMENT"}
	var rows []ledgertest.Row
	for i := range 5500 {
		d := fmt.Sprintf("MERCHANT%d %s %s", i%200, kinds[i%4], cities[i%5])
		if i%3 != 0 {
			d += fmt.Sprintf(" REF%d", i)
		}
		if i%7 == 0 {
			d += fmt.Sprintf(" #%d", i)
		}
		rows = append(rows, ledgertest.Row{Account: "wise-jan", Date: "2024-06-01", Amount: money.Minor(-100 * (i + 1)), Desc: d})
	}
	ids := ledgertest.Store(b, led, now, rows...)
	changes := make([]ledger.CategoryChange, 5000)
	for i := range changes {
		changes[i] = ledger.CategoryChange{ID: ids[i], Category: []string{food, "Health", "Groceries"}[i%200%3]}
	}
	if err := led.SetCategoryEach(changes); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if _, err := Suggest(led); err != nil {
			b.Fatal(err)
		}
	}
}

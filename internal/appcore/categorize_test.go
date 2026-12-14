package appcore

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/statement"
)

// categorizeCore returns a core holding the January Wise CAD fixture.
func categorizeCore(t *testing.T) *Core {
	t.Helper()
	c, _ := newTestCore(t)
	addTestAccount(t, c, ledger.Account{ID: "wise-jan", Institution: "Wise", Kind: statement.Multicurrency,
		Formats: []string{"wise-balance-csv"}, Currency: "CAD", Wallet: "Wise Jan", Match: "11111111"})
	ingestFixture(t, c, filepath.Join("..", "parsers", "wise", "testdata", "statement_11111111_CAD_2024-01-01_2024-01-31.csv"))
	return c
}

// onlyMatch returns the one row whose description contains text.
func onlyMatch(t *testing.T, c *Core, text string) MatchView {
	t.Helper()
	ms, err := c.Search(text, "contains", "", "", "")
	if err != nil || len(ms) != 1 {
		t.Fatalf("Search(%q) = %d rows, err %v; want one", text, len(ms), err)
	}
	return ms[0]
}

func TestCoreSearchFormatsAmounts(t *testing.T) {
	c := categorizeCore(t)
	if m := onlyMatch(t, c, "Sample Cafe"); m.Amount != "-12.34" || m.Date != "2024-01-05" || m.Wallet != "Wise Jan" {
		t.Errorf("card row = %+v, want amount -12.34, date 2024-01-05, wallet Wise Jan", m)
	}
	if m := onlyMatch(t, c, "Sample Payer"); m.Amount != "100.00" {
		t.Errorf("transfer amount = %q, want 100.00", m.Amount)
	}
}

func TestCoreListsAreNeverNil(t *testing.T) {
	c, _ := newTestCore(t)
	if got, err := c.Queue(); err != nil || got == nil {
		t.Errorf("Queue() on an empty ledger = %v, %v; want an empty slice", got, err)
	}
	if got, err := c.Rules(); err != nil || got == nil {
		t.Errorf("Rules() on an empty ledger = %v, %v; want an empty slice", got, err)
	}
	if got, err := c.Search("nothing like this", "contains", "", "", ""); err != nil || got == nil {
		t.Errorf("Search with no match = %v, %v; want an empty slice", got, err)
	}
	if got, err := c.Suggestions(); err != nil || got == nil {
		t.Errorf("Suggestions() on an empty ledger = %v, %v; want an empty slice", got, err)
	}
	if got, err := c.Dismissed(); err != nil || got == nil {
		t.Errorf("Dismissed() on an empty ledger = %v, %v; want an empty slice", got, err)
	}
}

func TestCoreApplyMessageWarnsExported(t *testing.T) {
	c := categorizeCore(t)
	for _, name := range []string{"Food", "Treats"} {
		if err := c.AddCategory(name); err != nil {
			t.Fatal(err)
		}
	}
	m := onlyMatch(t, c, "Sample Cafe")
	req := ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Food"}

	got, err := c.Apply(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Message != "Rows changed: 1." {
		t.Errorf("unexported Apply = %+v, want one change and no warning", got)
	}

	if _, err := c.led.ConfirmBatch("wise-jan", []int64{m.ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	req.Category = "Treats"
	got, err = c.Apply(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Message, "1 of them are already in Spendee") {
		t.Errorf("exported Apply = %+v, want the Spendee warning", got)
	}
}

// TestCoreApplyRollsBackWhenPairingFails: the change and the remembered rule
// are rolled back with the failed pairing.
func TestCoreApplyRollsBackWhenPairingFails(t *testing.T) {
	c := categorizeCore(t)
	if err := c.AddCategory("Food"); err != nil {
		t.Fatal(err)
	}
	m := onlyMatch(t, c, "Sample Cafe")
	state := func() any {
		rules, err := c.Rules()
		if err != nil {
			t.Fatal(err)
		}
		return []any{onlyMatch(t, c, "Sample Cafe"), rules}
	}
	wantRolledBack(t, c, state, func() error {
		_, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Food", Remember: true})
		return err
	})
}

func TestCoreApplyUnknownMode(t *testing.T) {
	c := categorizeCore(t)
	if err := c.AddCategory("Food"); err != nil {
		t.Fatal(err)
	}
	m := onlyMatch(t, c, "Sample Cafe")
	// categorize.Query.check covers each bad mode; one proves the error surfaces.
	if _, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "regex", IDs: []int64{m.ID}, Category: "Food"}); err == nil {
		t.Error("Apply with an unknown mode: no error")
	}
	if _, err := c.Search("Sample Cafe", "regex", "", "", ""); err == nil {
		t.Error("Search with an unknown mode: no error")
	}
	if got := onlyMatch(t, c, "Sample Cafe"); got.Category != "" {
		t.Errorf("a refused Apply left category %q", got.Category)
	}
}

func TestCoreApplyRefusesCategoryNotInList(t *testing.T) {
	c := categorizeCore(t)
	m := onlyMatch(t, c, "Sample Cafe")
	if _, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Invented"}); err == nil {
		t.Error("Apply with a category outside the list: no error")
	}
}

func TestCoreApplyRemembersRule(t *testing.T) {
	c := categorizeCore(t)
	if err := c.AddCategory("Food"); err != nil {
		t.Fatal(err)
	}
	m := onlyMatch(t, c, "Sample Cafe")
	got, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Food", Labels: []string{"Cafe"}, Remember: true})
	if err != nil || !got.RuleSaved {
		t.Fatalf("Apply = %+v, %v; want RuleSaved", got, err)
	}
	rules, err := c.Rules()
	if err != nil || len(rules) != 1 || rules[0].Pattern != "Sample Cafe" || rules[0].Mode != "contains" ||
		rules[0].Category != "Food" || !slices.Equal(rules[0].Labels, []string{"Cafe"}) {
		t.Fatalf("Rules() = %+v, %v", rules, err)
	}
	if err := c.RemoveRule(rules[0].ID); err != nil {
		t.Fatal(err)
	}
	if rules, _ = c.Rules(); len(rules) != 0 {
		t.Errorf("Rules() after RemoveRule = %+v, want none", rules)
	}
	if err := c.RemoveRule(999); err == nil {
		t.Error("RemoveRule of a missing rule: no error")
	}
}

// TestCoreApplyRangedRule: a remembered rule keeps the amount condition and its
// re-run leaves out rows outside it.
func TestCoreApplyRangedRule(t *testing.T) {
	c := xferCore(t)
	if err := c.AddCategory("Fees"); err != nil {
		t.Fatal(err)
	}
	xferAdd(t, c,
		xrow{"a", "2024-06-01", -500, "SAMPLE FEE A"},
		xrow{"a", "2024-06-02", -700, "SAMPLE FEE B"},
		xrow{"a", "2024-06-03", -5000, "SAMPLE FEE C"})
	_, err := c.Apply(ApplyRequest{Text: "SAMPLE FEE", Mode: "contains", Op: "<", Amount: "10",
		IDs: []int64{xferRow(t, c, "a", "SAMPLE FEE A").ID}, Category: "Fees", Remember: true})
	if err != nil {
		t.Fatal(err)
	}
	if rules, err := c.Rules(); err != nil || len(rules) != 1 || rules[0].Amount != "≤ 9.99" {
		t.Fatalf("Rules() = %+v, %v; want one rule with amount ≤ 9.99", rules, err)
	}
	for desc, want := range map[string]string{"SAMPLE FEE A": "Fees", "SAMPLE FEE B": "Fees", "SAMPLE FEE C": ""} {
		if got := xferRow(t, c, "a", desc).Category; got != want {
			t.Errorf("%s category = %q, want %q", desc, got, want)
		}
	}
}

func TestAddCategory(t *testing.T) {
	c, _ := newTestCore(t)
	if err := c.AddCategory("  Severance "); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.led.Categories(); !slices.Equal(got, []string{"Severance"}) {
		t.Errorf("Categories() = %q, want [Severance]", got)
	}
	for _, name := range []string{"Severance", " Severance ", "", "   "} {
		if err := c.AddCategory(name); err == nil {
			t.Errorf("AddCategory(%q): no error", name)
		}
	}
	if got, _ := c.led.Categories(); !slices.Equal(got, []string{"Severance"}) {
		t.Errorf("Categories() after refusals = %q, want [Severance]", got)
	}
}

// TestAddCategoryRunsRules: a rule naming a category not in the list applies
// once the category is added.
func TestAddCategoryRunsRules(t *testing.T) {
	c := xferCore(t)
	if _, err := c.led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE", Category: "Bills"}); err != nil {
		t.Fatal(err)
	}
	xferAdd(t, c, xrow{"a", "2024-05-01", -3000, "SAMPLE OUT"})
	if err := c.AddCategory("Bills"); err != nil {
		t.Fatal(err)
	}
	if x := xferRow(t, c, "a", "SAMPLE OUT"); x.Category != "Bills" || x.RuleID == 0 {
		t.Errorf("row = %q rule %d, want Bills set by the rule", x.Category, x.RuleID)
	}
}

// TestCoreRuleWritesRecheck: a saved rule applies to open rows at once, a more
// specific one takes over rows an older rule set, and deleting a rule hands
// its rows to the next match or back to the queue. Manual rows stay; labels
// only add.
func TestCoreRuleWritesRecheck(t *testing.T) {
	c := xferCore(t)
	for _, name := range []string{"Travel", "Food"} {
		if err := c.AddCategory(name); err != nil {
			t.Fatal(err)
		}
	}
	xferAdd(t, c,
		xrow{"a", "2024-06-01", -1100, "UBER EATS 1"},
		xrow{"a", "2024-06-02", -1200, "UBER TRIP 2"},
		xrow{"a", "2024-06-03", -1300, "UBER EATS 3"},
		xrow{"a", "2024-06-04", -1400, "UBER EATS 4"})
	apply := func(text, desc, cat string, labels []string, remember bool) {
		t.Helper()
		_, err := c.Apply(ApplyRequest{Text: text, Mode: "contains", IDs: []int64{xferRow(t, c, "a", desc).ID},
			Category: cat, Labels: labels, Remember: remember})
		if err != nil {
			t.Fatal(err)
		}
	}
	ruleID := func(pattern string) int64 {
		t.Helper()
		rules, err := c.Rules()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rules {
			if r.Pattern == pattern {
				return r.ID
			}
		}
		t.Fatalf("no rule %q in %+v", pattern, rules)
		return 0
	}
	want := func(step, desc, cat string, rule int64, labels ...string) {
		t.Helper()
		if x := xferRow(t, c, "a", desc); x.Category != cat || x.RuleID != rule || !slices.Equal(x.Labels, labels) {
			t.Errorf("%s: %q = %q rule %d %v, want %q rule %d %v", step, desc, x.Category, x.RuleID, x.Labels, cat, rule, labels)
		}
	}

	apply("UBER EATS 3", "UBER EATS 3", "Travel", nil, false)
	apply("UBER", "UBER TRIP 2", "Travel", nil, true)
	uber := ruleID("UBER")
	want("UBER saved", "UBER EATS 1", "Travel", uber)

	apply("UBER EATS", "UBER EATS 4", "Food", []string{"Delivery"}, true)
	eats := ruleID("UBER EATS")
	want("UBER EATS saved", "UBER EATS 1", "Food", eats, "Delivery")
	want("UBER EATS saved", "UBER EATS 3", "Travel", 0)

	if err := c.RemoveRule(eats); err != nil {
		t.Fatal(err)
	}
	want("UBER EATS removed", "UBER EATS 1", "Travel", uber, "Delivery")
	if err := c.RemoveRule(uber); err != nil {
		t.Fatal(err)
	}
	want("UBER removed", "UBER EATS 1", "", 0, "Delivery")
	want("UBER removed", "UBER TRIP 2", "Travel", 0)
}

// TestCoreRemoveRuleRollsBackWhenPairingFails: the deleted rule and the rows
// it handed back are restored together.
func TestCoreRemoveRuleRollsBackWhenPairingFails(t *testing.T) {
	c := xferCore(t)
	id := xferRule(t, c, "SAMPLE OUT", "Bills")
	xferAdd(t, c, xrow{"a", "2024-05-01", -30000, "SAMPLE OUT"})
	xferAuto(t, c)
	state := func() any {
		rules, err := c.Rules()
		if err != nil {
			t.Fatal(err)
		}
		return []any{xferRow(t, c, "a", "SAMPLE OUT"), rules}
	}
	if x := xferRow(t, c, "a", "SAMPLE OUT"); x.RuleID != id {
		t.Fatalf("row rule = %d, want %d before the removal", x.RuleID, id)
	}
	wantRolledBack(t, c, state, func() error { return c.RemoveRule(id) })
}

func TestAmountRange(t *testing.T) {
	str := func(b *int64) string {
		if b == nil {
			return "-"
		}
		return fmt.Sprint(*b)
	}
	for _, c := range []struct{ op, a, b, min, max string }{
		{"", "", "", "-", "-"},
		{"", "50", "", "-", "-"},
		{"=", "50", "", "5000", "5000"},
		{"<", "50", "", "-", "4999"},
		{"<=", "$1,000.5", "", "-", "100050"},
		{">", "1000", "", "100001", "-"},
		{">=", "1000", "", "100000", "-"},
		{"between", "10", "50", "1000", "5000"},
	} {
		min, max, err := amountRange(c.op, c.a, c.b)
		if err != nil || str(min) != c.min || str(max) != c.max {
			t.Errorf("amountRange(%q, %q, %q) = %s, %s, %v; want %s, %s", c.op, c.a, c.b, str(min), str(max), err, c.min, c.max)
		}
	}
	for _, c := range [][3]string{{"=", "", ""}, {"<", "0", ""}, {"=", "1.234", ""}, {"between", "10", ""}, {"~", "1", ""}} {
		if _, _, err := amountRange(c[0], c[1], c[2]); err == nil {
			t.Errorf("amountRange(%q, %q, %q) returned no error", c[0], c[1], c[2])
		}
	}
	n := func(v int64) *int64 { return &v }
	for want, b := range map[string][2]*int64{"any": {nil, nil}, "= 50.00": {n(5000), n(5000)}, "≤ 49.99": {nil, n(4999)},
		"≥ 1000.00": {n(100000), nil}, "10.00 to 50.00": {n(1000), n(5000)}} {
		if got := ruleAmount(b[0], b[1]); got != want {
			t.Errorf("ruleAmount = %q, want %q", got, want)
		}
	}
}

// coffeeCore returns a core where three Food rows share COFFEE, a fourth
// COFFEE row is uncategorized, and an older rule "SAMPLE COFFEE" gives Food.
func coffeeCore(t *testing.T) (*Core, int64) {
	t.Helper()
	c := xferCore(t)
	old := xferRule(t, c, "SAMPLE COFFEE", "Food")
	xferAdd(t, c,
		xrow{"a", "2024-06-01", -300, "SAMPLE COFFEE 1"},
		xrow{"a", "2024-06-02", -400, "MAPLE COFFEE BAR"},
		xrow{"a", "2024-06-03", -500, "JOE COFFEE"},
		xrow{"a", "2024-06-04", -600, "SAMPLE COFFEE 7"})
	for _, d := range []string{"SAMPLE COFFEE 1", "MAPLE COFFEE BAR", "JOE COFFEE"} {
		ledgertest.SetCategory(t, c.led, xferID(t, c, d), "Food")
	}
	return c, old
}

func TestSuggestionsAndDismiss(t *testing.T) {
	c, _ := coffeeCore(t)
	want := []SuggestionView{{Pattern: "COFFEE", Category: "Food", Agree: 3, Catch: 1, Kept: []KeptView{}}}
	check := func(step string, sugg []SuggestionView, dis []DismissalView) {
		t.Helper()
		gs, err := c.Suggestions()
		if err != nil || !reflect.DeepEqual(gs, sugg) {
			t.Errorf("%s: Suggestions = %+v, %v; want %+v", step, gs, err, sugg)
		}
		gd, err := c.Dismissed()
		if err != nil || !reflect.DeepEqual(gd, dis) {
			t.Errorf("%s: Dismissed = %+v, %v; want %+v", step, gd, err, dis)
		}
	}
	check("start", want, []DismissalView{})
	if err := c.DismissSuggestion("coffee", "Food"); err != nil {
		t.Fatal(err)
	}
	check("dismissed", []SuggestionView{}, []DismissalView{{Pattern: "COFFEE", Category: "Food"}})
	if err := c.RestoreSuggestion("COFFEE", "Food"); err != nil {
		t.Fatal(err)
	}
	check("restored", want, []DismissalView{})
	if err := c.DismissSuggestion(" ", "Food"); err == nil {
		t.Error("DismissSuggestion with a blank pattern: no error")
	}
}

func TestApplyOffersRedundant(t *testing.T) {
	c, old := coffeeCore(t)
	req := ApplyRequest{Text: "COFFEE", Mode: "contains", IDs: []int64{xferID(t, c, "JOE COFFEE")}, Category: "Food"}
	got, err := c.Apply(req)
	if err != nil || got.RuleID != 0 || got.Redundant == nil || len(got.Redundant) != 0 {
		t.Fatalf("Apply without Remember = %+v, %v; want no rule and an empty non-nil Redundant", got, err)
	}
	req.Remember = true
	got, err = c.Apply(req)
	if err != nil || !got.RuleSaved || got.RuleID == 0 {
		t.Fatalf("Apply with Remember = %+v, %v; want a saved rule with its ID", got, err)
	}
	if len(got.Redundant) != 1 || got.Redundant[0].ID != old || got.Redundant[0].Pattern != "SAMPLE COFFEE" {
		t.Errorf("Redundant = %+v, want the older SAMPLE COFFEE rule %d", got.Redundant, old)
	}
}

// TestRemoveRedundantKeepsCategories: removing the covered rule changes no
// row's category; its rows now belong to the new rule.
func TestRemoveRedundantKeepsCategories(t *testing.T) {
	c, old := coffeeCore(t)
	res, err := c.Apply(ApplyRequest{Text: "COFFEE", Mode: "contains", IDs: []int64{xferID(t, c, "JOE COFFEE")},
		Category: "Food", Remember: true})
	if err != nil {
		t.Fatal(err)
	}
	cats := func() (out []string) {
		for _, d := range []string{"SAMPLE COFFEE 1", "MAPLE COFFEE BAR", "JOE COFFEE", "SAMPLE COFFEE 7"} {
			out = append(out, xferRow(t, c, "a", d).Category)
		}
		return out
	}
	before := cats()
	if x := xferRow(t, c, "a", "SAMPLE COFFEE 7"); x.Category != "Food" || x.RuleID != old {
		t.Fatalf("SAMPLE COFFEE 7 = %q rule %d, want Food from the older rule %d", x.Category, x.RuleID, old)
	}
	if err := c.RemoveRedundant(res.RuleID, []int64{old + 100}); err == nil {
		t.Error("RemoveRedundant of a rule that is not covered: no error")
	}
	if err := c.RemoveRedundant(res.RuleID, []int64{old}); err != nil {
		t.Fatal(err)
	}
	if rules, err := c.Rules(); err != nil || len(rules) != 1 || rules[0].ID != res.RuleID {
		t.Errorf("Rules() = %+v, %v; want only the new rule", rules, err)
	}
	if x := xferRow(t, c, "a", "SAMPLE COFFEE 7"); x.Category != "Food" || x.RuleID != res.RuleID {
		t.Errorf("SAMPLE COFFEE 7 = %q rule %d, want Food credited to rule %d", x.Category, x.RuleID, res.RuleID)
	}
	if after := cats(); !slices.Equal(before, after) {
		t.Errorf("categories changed: %q -> %q", before, after)
	}
}

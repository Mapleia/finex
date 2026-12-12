package categorize

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
	"finex/internal/parsers/wise"
	"finex/internal/statement"
)

var now = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

const (
	janCSV = "statement_11111111_CAD_2024-01-01_2024-01-31.csv"
	febCSV = "statement_33333333_CAD_2024-02-01_2024-02-29.csv"
)

// setup opens a temp ledger with two Wise CAD accounts, each holding its
// fixture statement. The first account starts on start.
func setup(t *testing.T, start time.Time) *ledger.Ledger {
	t.Helper()
	led := ledgertest.Open(t)
	reg := &statement.Registry{}
	reg.Add(wise.Parser())
	for _, a := range []ledger.Account{
		{ID: "wise-jan", Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
			Currency: "CAD", Wallet: "Wise Jan", Match: "11111111", Start: start},
		{ID: "wise-feb", Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
			Currency: "CAD", Wallet: "Wise Feb", Match: "33333333"},
	} {
		if err := led.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	ledgertest.IngestWise(t, led, "wise-jan", janCSV, ledgertest.WiseFixture(t, janCSV), now)
	ledgertest.IngestWise(t, led, "wise-feb", febCSV, ledgertest.WiseFixture(t, febCSV), now)
	return led
}

func addCategories(t *testing.T, led *ledger.Ledger, names ...string) {
	t.Helper()
	if err := led.AddCategories(names...); err != nil {
		t.Fatal(err)
	}
}

// find returns the one stored row whose description contains text.
func find(t *testing.T, led *ledger.Ledger, text string) ledger.Txn {
	t.Helper()
	ms, err := Search(led, Query{Text: text, Mode: ledger.Contains})
	if err != nil || len(ms) != 1 {
		t.Fatalf("Search(%q) = %d rows, err %v; want exactly one", text, len(ms), err)
	}
	return ms[0].Txn
}

func ids(ms []Match) []int64 {
	var out []int64
	for _, m := range ms {
		out = append(out, m.Txn.ID)
	}
	return out
}

func descriptions(ms []Match) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Txn.Description)
	}
	return out
}

func mustApply(t *testing.T, led *ledger.Ledger, q Query, rowIDs []int64, c Change, remember bool) Result {
	t.Helper()
	res, err := Apply(led, q, rowIDs, c, remember)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

var cafe = Query{Text: "sample cafe", Mode: ledger.Contains}

func TestSearchContainsAndExact(t *testing.T) {
	led := setup(t, time.Time{})
	ms, err := Search(led, cafe)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 {
		t.Fatalf("contains found %d rows, want 3: %v", len(ms), descriptions(ms))
	}
	want := []time.Time{
		time.Date(2024, 2, 20, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 2, 10, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
	}
	for i, m := range ms {
		if !m.Txn.Date.Equal(want[i]) {
			t.Errorf("row %d dated %v, want %v (newest first)", i, m.Txn.Date, want[i])
		}
	}
	if ms[0].Wallet != "Wise Feb" || ms[2].Wallet != "Wise Jan" || ms[0].Currency != "CAD" {
		t.Errorf("wallets %q %q, currency %q; want the account's", ms[0].Wallet, ms[2].Wallet, ms[0].Currency)
	}

	ms, err = Search(led, Query{Text: "  Refund from Sample Cafe ", Mode: ledger.Exact})
	if err != nil || len(ms) != 1 {
		t.Fatalf("exact refund: %d rows, err %v; want 1", len(ms), err)
	}
	ms, err = Search(led, Query{Text: "Sample Cafe", Mode: ledger.Exact})
	if err != nil || len(ms) != 0 {
		t.Fatalf("exact partial: %d rows, err %v; want none and no error", len(ms), err)
	}
}

func TestSearchBlankText(t *testing.T) {
	led := setup(t, time.Time{})
	for _, q := range []Query{
		{Text: "", Mode: ledger.Contains},
		{Text: "  ", Mode: ledger.Contains},
		{Text: "", Mode: ledger.Exact},
		{Text: "cafe", Mode: "regex"},
		{Text: "cafe"},
	} {
		if ms, err := Search(led, q); err == nil || ms != nil {
			t.Errorf("Search(%+v) = %d rows, err %v; want an error and no rows", q, len(ms), err)
		}
	}
}

func TestSearchListsCategorized(t *testing.T) {
	led := setup(t, time.Time{})
	x := find(t, led, "Refund from")
	if err := led.SetCategory([]int64{x.ID}, "Food", nil); err != nil {
		t.Fatal(err)
	}
	ms, err := Search(led, cafe)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 || ms[0].Txn.Category != "Food" {
		t.Errorf("got %d rows, first category %q; want 3 with the refund still listed as Food", len(ms), ms[0].Txn.Category)
	}
}

func TestQueueSkipsCategorizedAndExported(t *testing.T) {
	led := setup(t, time.Time{})
	all, err := Queue(led)
	if err != nil || len(all) != 7 {
		t.Fatalf("Queue = %d rows, err %v; want all 7", len(all), err)
	}
	if err := led.SetCategory([]int64{find(t, led, "Refund from").ID}, "Food", nil); err != nil {
		t.Fatal(err)
	}
	card2 := find(t, led, "12.34 CAD")
	if _, err := led.ConfirmBatch("wise-jan", []int64{card2.ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}
	q, err := Queue(led)
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 5 {
		t.Fatalf("Queue = %d rows, want 5: %v", len(q), descriptions(q))
	}
	for _, m := range q {
		if m.Txn.Category != "" || m.Txn.BatchID != 0 {
			t.Errorf("queue holds %q with category %q batch %d", m.Txn.Description, m.Txn.Category, m.Txn.BatchID)
		}
	}
}

func TestQueueIncludesRowsBeforeStart(t *testing.T) {
	led := setup(t, time.Date(2024, 1, 8, 0, 0, 0, 0, time.UTC))
	card2 := find(t, led, "12.34 CAD") // dated 2024-01-05, before Start
	q, err := Queue(led)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ids(q), card2.ID) {
		t.Error("Queue omits a row dated before the account's Start")
	}
	ms, err := Search(led, Query{Text: "12.34 CAD", Mode: ledger.Contains})
	if err != nil || len(ms) != 1 {
		t.Errorf("Search found %d rows, err %v; want the row before Start", len(ms), err)
	}
}

func TestApplyRejectsIDsOutsideSearch(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food")
	ms, _ := Search(led, cafe)
	other := find(t, led, "Sent money")
	_, err := Apply(led, cafe, append(ids(ms), other.ID), Change{Category: "Food"}, false)
	if err == nil {
		t.Fatal("Apply accepted an id outside the search")
	}
	after, _ := Search(led, cafe)
	for _, m := range after {
		if m.Txn.Category != "" {
			t.Errorf("%q changed to %q despite the refusal", m.Txn.Description, m.Txn.Category)
		}
	}
}

func TestApplyEmptySelection(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Groceries")
	ms, _ := Search(led, cafe)
	one := ids(ms)[:1]
	food := Change{Category: "Groceries"}
	for name, run := range map[string]func() error{
		"nil ids":          func() error { _, err := Apply(led, cafe, nil, food, false); return err },
		"repeated id":      func() error { _, err := Apply(led, cafe, []int64{one[0], one[0]}, food, false); return err },
		"empty change":     func() error { _, err := Apply(led, cafe, one, Change{Labels: []string{" ", ""}}, false); return err },
		"unknown category": func() error { _, err := Apply(led, cafe, one, Change{Category: "Grocieries"}, false); return err },
		"comma label":      func() error { _, err := Apply(led, cafe, one, Change{Labels: []string{"a,b"}}, false); return err },
		"blank query":      func() error { _, err := Apply(led, Query{Mode: ledger.Contains}, one, food, false); return err },
	} {
		if run() == nil {
			t.Errorf("%s: Apply returned no error", name)
		}
	}
	if x := find(t, led, "Refund from"); x.Category != "" {
		t.Errorf("a refused Apply changed a row to %q", x.Category)
	}
}

func TestApplyAddsLabelsKeepsOthers(t *testing.T) {
	led := setup(t, time.Time{})
	x := find(t, led, "Refund from")
	if err := led.SetCategory([]int64{x.ID}, "", []string{"Corner Roasters"}); err != nil {
		t.Fatal(err)
	}
	q := Query{Text: "Refund from", Mode: ledger.Contains}
	mustApply(t, led, q, []int64{x.ID}, Change{Labels: []string{"Acme", " ", "Acme"}}, false)
	got := find(t, led, "Refund from").Labels
	if want := []string{"Corner Roasters", "Acme"}; !reflect.DeepEqual(got, want) {
		t.Errorf("labels = %q, want %q", got, want)
	}
}

func TestApplyCountsExported(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food")
	x := find(t, led, "12.34 CAD")
	if _, err := led.ConfirmBatch("wise-jan", []int64{x.ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}
	res := mustApply(t, led, cafe, []int64{x.ID}, Change{Category: "Food"}, false)
	if res.Changed != 1 || res.Exported != 1 {
		t.Errorf("Result = %+v, want Changed 1 and Exported 1", res)
	}
	if got := find(t, led, "12.34 CAD").Category; got != "Food" {
		t.Errorf("category = %q, want Food", got)
	}
}

func TestApplyRemember(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food")
	ms, _ := Search(led, cafe)
	res := mustApply(t, led, cafe, ids(ms), Change{Category: "Food", Labels: []string{"Cafe"}}, true)
	if res.RuleID == 0 || res.Changed != 3 {
		t.Fatalf("Result = %+v, want a rule id and 3 changed", res)
	}
	rules, err := led.Rules()
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules = %v, err %v", rules, err)
	}
	r := rules[0]
	if r.ID != res.RuleID || r.Mode != ledger.Contains || r.Pattern != "sample cafe" || r.Category != "Food" || !reflect.DeepEqual(r.Labels, []string{"Cafe"}) {
		t.Errorf("rule = %+v", r)
	}
	if res := mustApply(t, led, cafe, ids(ms)[:1], Change{Labels: []string{"x"}}, false); res.RuleID != 0 {
		t.Errorf("RuleID = %d without remember", res.RuleID)
	}
}

func TestApplyLabelsOnlyKeepsCategories(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food")
	refund := find(t, led, "Refund from")
	if err := led.SetCategory([]int64{refund.ID}, "Food", nil); err != nil {
		t.Fatal(err)
	}
	ms, _ := Search(led, cafe)
	res := mustApply(t, led, cafe, ids(ms), Change{Labels: []string{"Cafe"}}, false)
	if res.Changed != 3 {
		t.Errorf("Changed = %d, want 3", res.Changed)
	}
	if got := find(t, led, "Refund from"); got.Category != "Food" || !slices.Equal(got.Labels, []string{"Cafe"}) {
		t.Errorf("categorized row = %q %q, want Food [Cafe]", got.Category, got.Labels)
	}
	if got := find(t, led, "12.34 CAD"); got.Category != "" || !slices.Equal(got.Labels, []string{"Cafe"}) {
		t.Errorf("uncategorized row = %q %q, want none [Cafe]", got.Category, got.Labels)
	}
}

// TestApplyRulesTieGoesToOlder: rules equally specific; the older one wins.
func TestApplyRulesTieGoesToOlder(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food", "Eating out")
	for _, c := range []string{"Food", "Eating out"} {
		if _, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "sample cafe", Category: c}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := applyCount(led)
	if err != nil || n != 3 {
		t.Fatalf("ApplyRules = %d, %v; want 3", n, err)
	}
	if got := find(t, led, "12.34 CAD").Category; got != "Food" {
		t.Errorf("category = %q, want the older rule's Food", got)
	}
	if n, err := applyCount(led); err != nil || n != 0 {
		t.Errorf("second run = %d, %v; want 0", n, err)
	}
}

func TestApplyRulesLabelsRuleFirst(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Salary")
	var salary int64
	for _, r := range []ledger.Rule{
		{Mode: ledger.Contains, Pattern: "received money", Labels: []string{"Acme"}},
		{Mode: ledger.Contains, Pattern: "received money", Category: "Salary"},
	} {
		id, err := led.AddRule(r)
		if err != nil {
			t.Fatal(err)
		}
		salary = id
	}
	if n, err := applyCount(led); err != nil || n != 2 {
		t.Fatalf("ApplyRules = %d, %v; want 2", n, err)
	}
	ms, _ := Search(led, Query{Text: "Received money", Mode: ledger.Contains})
	if len(ms) != 2 {
		t.Fatalf("found %d received-money rows, want 2", len(ms))
	}
	for _, m := range ms {
		if m.Txn.Category != "Salary" || !slices.Equal(m.Txn.Labels, []string{"Acme"}) || m.Txn.RuleID != salary {
			t.Errorf("%q = %q %q rule %d, want Salary [Acme] rule %d", m.Txn.Description, m.Txn.Category, m.Txn.Labels, m.Txn.RuleID, salary)
		}
	}
}

func TestApplyRulesStaleCategory(t *testing.T) {
	led := setup(t, time.Time{})
	// A rule left from before removals deleted their rules: Food isn't listed.
	addCategories(t, led, "Other")
	if _, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "sample cafe", Category: "Food", Labels: []string{"Cafe"}}); err != nil {
		t.Fatal(err)
	}
	n, err := applyCount(led)
	if err != nil || n != 3 {
		t.Fatalf("ApplyRules = %d, %v; want 3", n, err)
	}
	got := find(t, led, "12.34 CAD")
	if got.Category != "" || !slices.Equal(got.Labels, []string{"Cafe"}) || got.RuleID != 0 {
		t.Errorf("row = %q %q rule %d, want uncategorized [Cafe] and no rule", got.Category, got.Labels, got.RuleID)
	}
	if n, _ := applyCount(led); n != 0 {
		t.Errorf("second run = %d, want 0: the labels are already there", n)
	}
}

// TestApplyClearsRuleID: a hand change to a rule-categorized row, of its
// category or only its labels, makes it manual.
func TestApplyClearsRuleID(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food", "Other")
	if _, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "sample cafe", Category: "Food"}); err != nil {
		t.Fatal(err)
	}
	if n, err := applyCount(led); err != nil || n != 3 {
		t.Fatalf("ApplyRules = %d, %v; want 3", n, err)
	}
	ms, _ := Search(led, cafe)
	if ms[0].Txn.RuleID == 0 {
		t.Fatal("ApplyRules set no rule id")
	}
	mustApply(t, led, cafe, ids(ms)[:1], Change{Category: "Other"}, false)
	mustApply(t, led, cafe, ids(ms)[1:2], Change{Labels: []string{"Cafe"}}, false)
	after, _ := Search(led, cafe)
	want := []int64{0, 0, ms[2].Txn.RuleID} // category changed, labels changed, untouched
	for i, m := range after {
		if m.Txn.RuleID != want[i] {
			t.Errorf("row %d rule = %d, want %d", i, m.Txn.RuleID, want[i])
		}
	}
}

// applyCount is ApplyRules counting the rows it changed.
func applyCount(led *ledger.Ledger) (int, error) {
	ids, err := ApplyRules(led)
	return len(ids), err
}

// storeRows stores synthetic June rows in wise-jan and returns their ids.
func storeRows(t *testing.T, led *ledger.Ledger, descs ...string) []int64 {
	t.Helper()
	rows := make([]ledgertest.Row, len(descs))
	for i, d := range descs {
		rows[i] = ledgertest.Row{Account: "wise-jan", Date: "2024-06-01", Amount: money.Minor(-100 * (i + 1)), Desc: d}
	}
	return ledgertest.Store(t, led, now, rows...)
}

// addRules stores rules in order and returns their ids.
func addRules(t *testing.T, led *ledger.Ledger, rules ...ledger.Rule) []int64 {
	t.Helper()
	ids := make([]int64, len(rules))
	for i, r := range rules {
		id, err := led.AddRule(r)
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	return ids
}

var (
	uber     = ledger.Rule{Mode: ledger.Contains, Pattern: "UBER", Category: "Travel", Labels: []string{"Ride"}}
	uberEats = ledger.Rule{Mode: ledger.Contains, Pattern: "UBER EATS", Category: "Food", Labels: []string{"Delivery"}}
)

// TestApplyRulesBySpecificity: the most specific matching rule sets the
// category and the rule id, whatever the creation order: exact before
// contains, then the longer pattern. Labels come from every matching rule.
func TestApplyRulesBySpecificity(t *testing.T) {
	cases := []struct {
		name  string
		rules []ledger.Rule // in creation order
		win   int           // index of the rule that sets the category
	}{
		{"specific rule newer", []ledger.Rule{uber, uberEats}, 1},
		{"specific rule older", []ledger.Rule{uberEats, uber}, 0},
		{"exact beats an older contains", []ledger.Rule{
			{Mode: ledger.Contains, Pattern: "uber eats 1", Category: "Travel", Labels: []string{"Ride"}},
			{Mode: ledger.Exact, Pattern: "UBER EATS 1", Category: "Food", Labels: []string{"Delivery"}}}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			led := setup(t, time.Time{})
			addCategories(t, led, "Travel", "Food")
			storeRows(t, led, "UBER EATS 1")
			ruleIDs := addRules(t, led, tc.rules...)
			if _, err := applyCount(led); err != nil {
				t.Fatal(err)
			}
			x := find(t, led, "UBER EATS 1")
			labels := slices.Sorted(slices.Values(x.Labels))
			if x.Category != tc.rules[tc.win].Category || x.RuleID != ruleIDs[tc.win] || !slices.Equal(labels, []string{"Delivery", "Ride"}) {
				t.Errorf("row = %q rule %d %v; want %q rule %d [Delivery Ride]",
					x.Category, x.RuleID, x.Labels, tc.rules[tc.win].Category, ruleIDs[tc.win])
			}
		})
	}
}

// TestApplyRulesSkipsClosedRows: exported, held and Transfer rows keep what
// they have when a more specific rule arrives.
func TestApplyRulesSkipsClosedRows(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Travel", "Food")
	rows := storeRows(t, led, "UBER EATS 1", "UBER EATS 2", "UBER EATS 3")
	addRules(t, led, uber)
	if n, err := applyCount(led); err != nil || n != 3 {
		t.Fatalf("ApplyRules = %d, %v; want 3", n, err)
	}
	if _, err := led.ConfirmBatch("wise-jan", rows[:1], nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}
	if err := led.Hold(rows[1:2]); err != nil {
		t.Fatal(err)
	}
	// Transfer as pairing writes it: no rule id.
	if err := led.SetCategoryEach([]ledger.CategoryChange{{ID: rows[2], Category: ledger.TransferCategory}}); err != nil {
		t.Fatal(err)
	}
	before := ledgertest.Txns(t, led, "wise-jan")
	addRules(t, led, uberEats)
	if n, err := applyCount(led); err != nil || n != 0 {
		t.Errorf("ApplyRules = %d, %v; want 0", n, err)
	}
	if after := ledgertest.Txns(t, led, "wise-jan"); !reflect.DeepEqual(after, before) {
		t.Errorf("rows changed:\n got  %+v\n want %+v", after, before)
	}
}

func TestEditSetsExactCategoryAndLabels(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food")
	x := find(t, led, "Refund from")
	if err := led.SetCategory([]int64{x.ID}, "", []string{"Old", "Keep"}); err != nil {
		t.Fatal(err)
	}
	if err := Edit(led, x.ID, " Food ", []string{" Keep ", "", "New", "keep"}); err != nil {
		t.Fatal(err)
	}
	got := find(t, led, "Refund from")
	if got.Category != "Food" || !slices.Equal(got.Labels, []string{"Keep", "New"}) || got.RuleID != 0 {
		t.Errorf("row = %q %v rule %d, want Food [Keep New] rule 0", got.Category, got.Labels, got.RuleID)
	}
	if err := Edit(led, x.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if got := find(t, led, "Refund from"); got.Category != "" || len(got.Labels) != 0 {
		t.Errorf("cleared row = %q %v, want uncategorized with no labels", got.Category, got.Labels)
	}
}

// TestEditKeepsUnlistedCategory: a row whose category is no longer in the
// list can still have its labels edited with that category unchanged.
func TestEditKeepsUnlistedCategory(t *testing.T) {
	led := setup(t, time.Time{})
	x := find(t, led, "Refund from")
	if err := led.SetCategory([]int64{x.ID}, "Gone", nil); err != nil {
		t.Fatal(err)
	}
	if err := Edit(led, x.ID, "Gone", []string{"New"}); err != nil {
		t.Fatal(err)
	}
	if got := find(t, led, "Refund from"); got.Category != "Gone" || !slices.Equal(got.Labels, []string{"New"}) {
		t.Errorf("row = %q %v, want Gone [New]", got.Category, got.Labels)
	}
}

func TestEditRefuses(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food")
	exported, held := find(t, led, "12.34 CAD"), find(t, led, "Refund from")
	if _, err := led.ConfirmBatch("wise-jan", []int64{exported.ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}
	if err := led.Hold([]int64{held.ID}); err != nil {
		t.Fatal(err)
	}
	other := find(t, led, "Sent money")
	for name, run := range map[string]func() error{
		"exported":         func() error { return Edit(led, exported.ID, "Food", nil) },
		"held":             func() error { return Edit(led, held.ID, "Food", nil) },
		"unknown row":      func() error { return Edit(led, 999999, "Food", nil) },
		"zero id":          func() error { return Edit(led, 0, "Food", nil) },
		"unknown category": func() error { return Edit(led, other.ID, "Fod", nil) },
		"comma label":      func() error { return Edit(led, other.ID, "", []string{"a,b"}) },
	} {
		if run() == nil {
			t.Errorf("%s: Edit returned no error", name)
		}
	}
	if x := find(t, led, "Sent money"); x.Category != "" || len(x.Labels) != 0 {
		t.Errorf("a refused Edit changed a row to %q %v", x.Category, x.Labels)
	}
}

func hundredths(n int64) *int64 { return &n }

func TestSearchAmountRange(t *testing.T) {
	led := setup(t, time.Time{})
	jan := func(ms []Match) []string {
		var out []string
		for _, d := range descriptions(ms) {
			if strings.Contains(d, "Sample") {
				out = append(out, d)
			}
		}
		return out
	}
	small, err := Search(led, Query{Text: "sample", Mode: ledger.Contains, Min: hundredths(1000), Max: hundredths(1234)})
	if err != nil {
		t.Fatal(err)
	}
	if got := jan(small); len(got) != 1 || !strings.Contains(got[0], "12.34 CAD") {
		t.Errorf("10.00 to 12.34 = %q, want only the 12.34 cafe row", got)
	}
	big, _ := Search(led, Query{Text: "sample", Mode: ledger.Contains, Min: hundredths(5000), Max: hundredths(5000)})
	if got := jan(big); len(got) != 1 || !strings.Contains(got[0], "Sent money") {
		t.Errorf("exactly 50.00 = %q, want the 50.00 debit (sign ignored, bounds inclusive)", got)
	}
	for name, q := range map[string]Query{
		"min over max": {Text: "sample", Mode: ledger.Contains, Min: hundredths(10), Max: hundredths(5)},
		"negative":     {Text: "sample", Mode: ledger.Contains, Min: hundredths(-1)},
	} {
		if _, err := Search(led, q); err == nil {
			t.Errorf("%s: Search returned no error", name)
		}
	}
}

func TestRangedRulesSplitOneDescription(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Small", "Big", "Any")
	for _, r := range []ledger.Rule{
		{Mode: ledger.Contains, Pattern: "sample", Category: "Any"},
		{Mode: ledger.Contains, Pattern: "sample", Category: "Small", Max: hundredths(2000)},
		{Mode: ledger.Contains, Pattern: "sample", Category: "Big", Min: hundredths(5000)},
	} {
		if _, err := led.AddRule(r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ApplyRules(led); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{"12.34 CAD": "Small", "Sent money to Sample Person": "Big"} {
		if got := find(t, led, text).Category; got != want {
			t.Errorf("%q = %q, want %q", text, got, want)
		}
	}
	rules, _ := led.Rules()
	if rules[2].Category != "Any" || rules[0].Max == nil || *rules[0].Max != 2000 {
		t.Errorf("rules = %+v, want the unranged rule last and bounds kept", rules)
	}
}

// TestPairedRowsCannotBeApplied: Search marks both sides of a pair, a refused
// pair marks nothing, and Apply refuses a paired row before writing anything.
func TestPairedRowsCannotBeApplied(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Gifts")
	ids := ledgertest.Store(t, led, now,
		ledgertest.Row{Account: "wise-jan", Date: "2024-06-01", Amount: -2500, Desc: "SAMPLE MOVE"},
		ledgertest.Row{Account: "wise-feb", Date: "2024-06-01", Amount: 2500, Desc: "SAMPLE MOVE"},
		ledgertest.Row{Account: "wise-jan", Date: "2024-06-02", Amount: -700, Desc: "SAMPLE MOVE"})
	if err := led.AddPairs([]ledger.NewPair{{OutID: ids[0], InID: ids[1], How: ledger.ByAmount}}, nil, now); err != nil {
		t.Fatal(err)
	}
	q := Query{Text: "SAMPLE MOVE", Mode: ledger.Contains}
	ms, err := Search(led, q)
	if err != nil {
		t.Fatal(err)
	}
	paired := map[int64]bool{}
	for _, m := range ms {
		paired[m.Txn.ID] = m.Paired
	}
	if want := map[int64]bool{ids[0]: true, ids[1]: true, ids[2]: false}; !reflect.DeepEqual(paired, want) {
		t.Errorf("Paired = %v, want %v", paired, want)
	}
	before := ledgertest.Txns(t, led, "wise-jan")
	_, err = Apply(led, q, []int64{ids[2], ids[0]}, Change{Category: "Gifts"}, false)
	if err == nil || !strings.Contains(err.Error(), "paired") {
		t.Errorf("Apply with a paired row = %v, want a refusal naming the pair", err)
	}
	if after := ledgertest.Txns(t, led, "wise-jan"); !reflect.DeepEqual(after, before) {
		t.Error("a refused Apply wrote rows")
	}
	mustApply(t, led, q, []int64{ids[2]}, Change{Category: "Gifts"}, false)
}

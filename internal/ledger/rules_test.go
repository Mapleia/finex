package ledger

import (
	"reflect"
	"testing"
)

// TestRulesRoundTrip: Rules lists by priority: exact first, then the longer
// pattern, then the older rule.
func TestRulesRoundTrip(t *testing.T) {
	l := openTemp(t)
	added := []Rule{
		{Mode: Contains, Pattern: "  shop ", Category: "Food & Drink"},
		{Mode: Contains, Pattern: "corner shop", Category: "Food & Drink"},
		{Mode: Contains, Pattern: "cafe", Category: "Food & Drink"},
		{Mode: Exact, Pattern: "PAYROLL ACME", Category: "Salary", Labels: []string{"Acme"}},
	}
	for i, r := range added {
		id, err := l.AddRule(r)
		if err != nil {
			t.Fatal(err)
		}
		added[i].ID = id
	}
	added[0].Pattern = "shop"
	want := []Rule{added[3], added[1], added[0], added[2]}
	got, err := l.Rules()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Rules:\n got  %+v\n want %+v", got, want)
	}
	if err := l.RemoveRule(want[0].ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := l.Rules(); !reflect.DeepEqual(left, want[1:]) {
		t.Errorf("after RemoveRule: %+v", left)
	}
	if err := l.RemoveRule(999); err == nil {
		t.Error("RemoveRule(999) succeeded")
	}
}

// TestAddRuleRefusesTransfer: Transfer belongs to pairing, and the refusal
// is a sentence the page can show.
func TestAddRuleRefusesTransfer(t *testing.T) {
	_, err := openTemp(t).AddRule(Rule{Mode: Contains, Pattern: "shop", Category: TransferCategory})
	if want := "Transfer is set by pairing, not by rules."; err == nil || err.Error() != want {
		t.Errorf("AddRule(Transfer) = %v, want %q", err, want)
	}
}

func TestAddRuleRejectsBlank(t *testing.T) {
	l := openTemp(t)
	for _, r := range []Rule{
		{Mode: Contains, Pattern: "", Category: "Food"},
		{Mode: Contains, Pattern: "   ", Category: "Food"},
		{Mode: "regex", Pattern: "shop", Category: "Food"},
		{Mode: Contains, Pattern: "shop", Category: ""},
		{Mode: Contains, Pattern: "shop", Labels: []string{"a,b"}},
	} {
		if _, err := l.AddRule(r); err == nil {
			t.Errorf("AddRule(%+v) succeeded", r)
		}
	}
	if got, err := l.Rules(); err != nil || len(got) != 0 {
		t.Errorf("Rules = %+v, %v; want none", got, err)
	}
}

func TestMatchModeMatches(t *testing.T) {
	for _, c := range []struct {
		mode          MatchMode
		pattern, desc string
		want          bool
	}{
		{Contains, "CAFE", "Sample cafe visit", true},
		{Exact, "sample cafe", " Sample Cafe ", true},
		{Exact, "cafe", "Sample Cafe", false},
		{Contains, "", "anything", false},
		{Exact, " ", "", false},
		{"regex", "a", "a", false},
	} {
		if got := c.mode.Matches(c.pattern, c.desc); got != c.want {
			t.Errorf("Matches(%q, %q, %q) = %v, want %v", c.mode, c.pattern, c.desc, got, c.want)
		}
	}
}

func TestMatchModeValid(t *testing.T) {
	for m, want := range map[MatchMode]bool{Contains: true, Exact: true, "regex": false, "": false} {
		if got := m.Valid(); got != want {
			t.Errorf("%q.Valid() = %v, want %v", m, got, want)
		}
	}
}

// TestRuleIDOutlivesItsRule: RemoveRule alone leaves rule_id on its rows
// (appcore re-checks them in the same transaction), and the id is never
// given to a new rule.
func TestRuleIDOutlivesItsRule(t *testing.T) {
	l := pairLedger(t)
	if err := l.AddCategories("Bills"); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, p := range []string{"SAMPLE ONE", "SAMPLE TWO"} {
		id, err := l.AddRule(Rule{Mode: Contains, Pattern: p, Category: "Bills"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	x := addRow(t, l, "chq", day(2024, 6, 1), -1000, "SAMPLE TWO", "")
	if err := l.SetCategoryEach([]CategoryChange{{ID: x, Category: "Bills", RuleID: ids[1]}}); err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveRule(ids[1]); err != nil {
		t.Fatal(err)
	}
	if got := row(t, l, x).RuleID; got != ids[1] {
		t.Errorf("RuleID after the rule is deleted = %d, want %d", got, ids[1])
	}
	next, err := l.AddRule(Rule{Mode: Contains, Pattern: "SAMPLE THREE", Category: "Bills"})
	if err != nil {
		t.Fatal(err)
	}
	if next <= ids[1] {
		t.Errorf("new rule id %d reuses a deleted one (last was %d)", next, ids[1])
	}
}

// TestMirrorTakesRuleCategorized: a row a rule categorized can be mirrored,
// and pairing then owns its category.
func TestMirrorTakesRuleCategorized(t *testing.T) {
	l := pairLedger(t)
	if err := l.AddCategories("Bills"); err != nil {
		t.Fatal(err)
	}
	rule, err := l.AddRule(Rule{Mode: Contains, Pattern: "SAMPLE GIC", Category: "Bills"})
	if err != nil {
		t.Fatal(err)
	}
	x := addRow(t, l, "chq", day(2024, 6, 3), -50000, "SAMPLE GIC PURCHASE", "")
	if err := l.SetCategoryEach([]CategoryChange{{ID: x, Category: "Bills", RuleID: rule}}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.AddMirrorRows("gic", []int64{x}, nil, at); err != nil {
		t.Fatal(err)
	}
	if got := row(t, l, x); got.Category != TransferCategory || got.RuleID != 0 {
		t.Errorf("mirrored row = %q rule %d, want %s and no rule", got.Category, got.RuleID, TransferCategory)
	}
}

package ledger

import (
	"reflect"
	"testing"
)

func TestLabelsCountsRuleUses(t *testing.T) {
	l := openTemp(t)
	if got, err := l.Labels(); err != nil || len(got) != 0 {
		t.Fatalf("Labels() on an empty ledger = %v, %v", got, err)
	}
	for _, r := range []Rule{
		{Mode: Contains, Pattern: "a", Labels: []string{"Trip", "x"}},
		{Mode: Contains, Pattern: "b", Labels: []string{"Trip"}},
	} {
		if _, err := l.AddRule(r); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := l.Labels(); err != nil || !reflect.DeepEqual(got, map[string]int{"Trip": 2, "x": 1}) {
		t.Errorf("Labels() = %v, %v", got, err)
	}
}

func TestSetLabelsEach(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	txns := mustTxns(t, l, "stub-visa")
	if _, err := l.ConfirmBatch("stub-visa", []int64{txns[1].ID}, nil, day(2026, 2, 1), day(2026, 3, 1)); err != nil {
		t.Fatal(err)
	}
	if err := l.SetCategoryEach([]CategoryChange{{ID: txns[1].ID, Category: "Food", Labels: []string{"Trip"}}}); err != nil {
		t.Fatal(err)
	}
	rule, err := l.AddRule(Rule{Mode: Contains, Pattern: "grocer", Labels: []string{"Home", "Trip"}})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := l.AddRule(Rule{Mode: Contains, Pattern: "noodle", Labels: []string{"Trip"}})
	if err != nil {
		t.Fatal(err)
	}
	err = l.SetLabelsEach([]LabelEdit{{ID: txns[0].ID, Labels: []string{"Trip"}}, {ID: txns[1].ID}},
		[]LabelEdit{{ID: rule, Labels: []string{"Home"}}}, []int64{gone})
	if err != nil {
		t.Fatal(err)
	}
	got := mustTxns(t, l, "stub-visa")
	rules, err := l.Rules()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got[0].Labels, []string{"Trip"}) || len(got[1].Labels) != 0 {
		t.Errorf("txn labels = %v and %v; want [Trip] and none", got[0].Labels, got[1].Labels)
	}
	if got[1].BatchID == 0 || got[1].Category != "Food" {
		t.Errorf("exported row = %+v; want only its labels changed", got[1])
	}
	if len(rules) != 1 || rules[0].ID != rule || !reflect.DeepEqual(rules[0].Labels, []string{"Home"}) {
		t.Errorf("rules = %+v; want only rule %d, labelled [Home]", rules, rule)
	}

	// Each refused call writes nothing, even the edits listed before the bad one.
	ok := []LabelEdit{{ID: txns[0].ID, Labels: []string{"Changed"}}}
	for name, call := range map[string]func() error{
		"unknown rule": func() error { return l.SetLabelsEach(ok, []LabelEdit{{ID: rule + 100}}, nil) },
		"unknown txn":  func() error { return l.SetLabelsEach(append(ok, LabelEdit{ID: txns[2].ID + 100}), nil, nil) },
		"unknown drop": func() error { return l.SetLabelsEach(ok, nil, []int64{rule, gone}) },
		"blank label": func() error {
			return l.SetLabelsEach(append(ok, LabelEdit{ID: txns[2].ID, Labels: []string{" "}}), nil, nil)
		},
		"comma label":   func() error { return l.SetLabelsEach(ok, []LabelEdit{{ID: rule, Labels: []string{"a,b"}}}, nil) },
		"nothing given": func() error { return l.SetLabelsEach(nil, nil, nil) },
	} {
		if err := call(); err == nil {
			t.Errorf("SetLabelsEach with %s succeeded", name)
		}
		if !reflect.DeepEqual(mustTxns(t, l, "stub-visa"), got) {
			t.Fatalf("a refused SetLabelsEach (%s) changed rows", name)
		}
		if after, err := l.Rules(); err != nil || !reflect.DeepEqual(after, rules) {
			t.Fatalf("a refused SetLabelsEach (%s) changed rules: %v, %v", name, after, err)
		}
	}
}

func TestCheckLabel(t *testing.T) {
	for l, bad := range map[string]bool{"Cafe": false, "two words": false, "": true, "  ": true, "a,b": true, ",": true} {
		if err := CheckLabel(l); (err != nil) != bad {
			t.Errorf("CheckLabel(%q) = %v, want error %v", l, err, bad)
		}
	}
}

func TestTxnExported(t *testing.T) {
	for _, tc := range []struct {
		x    Txn
		want bool
	}{{Txn{}, false}, {Txn{BatchID: 3}, true}, {Txn{Held: true}, true}, {Txn{BatchID: 3, Held: true}, true}} {
		if got := tc.x.Exported(); got != tc.want {
			t.Errorf("%+v.Exported() = %v, want %v", tc.x, got, tc.want)
		}
	}
}

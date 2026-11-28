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
	rule, err := l.AddRule(Rule{Mode: Contains, Pattern: "grocer", Labels: []string{"Home", "Trip"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.SetLabelsEach([]LabelEdit{{ID: txns[0].ID, Labels: []string{"Trip"}}}, []LabelEdit{{ID: rule}}); err != nil {
		t.Fatal(err)
	}
	got := mustTxns(t, l, "stub-visa")
	rules, err := l.Rules()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got[0].Labels, []string{"Trip"}) || len(rules[0].Labels) != 0 {
		t.Fatalf("after SetLabelsEach: txn labels %v, rule labels %v", got[0].Labels, rules[0].Labels)
	}

	// Each refused call writes nothing, even the edits listed before the bad one.
	if _, err := l.ConfirmBatch("stub-visa", []int64{txns[1].ID}, nil, day(2026, 2, 1), day(2026, 3, 1)); err != nil {
		t.Fatal(err)
	}
	got = mustTxns(t, l, "stub-visa")
	ok := []LabelEdit{{ID: txns[0].ID, Labels: []string{"Changed"}}}
	for name, call := range map[string]func() error{
		"unknown rule": func() error { return l.SetLabelsEach(ok, []LabelEdit{{ID: rule + 100}}) },
		"unknown txn":  func() error { return l.SetLabelsEach(append(ok, LabelEdit{ID: txns[2].ID + 100}), nil) },
		"exported txn": func() error { return l.SetLabelsEach(append(ok, LabelEdit{ID: txns[1].ID}), nil) },
		"blank label": func() error {
			return l.SetLabelsEach(append(ok, LabelEdit{ID: txns[2].ID, Labels: []string{" "}}), nil)
		},
		"comma label":   func() error { return l.SetLabelsEach(ok, []LabelEdit{{ID: rule, Labels: []string{"a,b"}}}) },
		"nothing given": func() error { return l.SetLabelsEach(nil, nil) },
	} {
		if err := call(); err == nil {
			t.Errorf("SetLabelsEach with %s succeeded", name)
		}
		if !reflect.DeepEqual(mustTxns(t, l, "stub-visa"), got) {
			t.Fatalf("a refused SetLabelsEach (%s) changed rows", name)
		}
	}
	if after, err := l.Rules(); err != nil || !reflect.DeepEqual(after, rules) {
		t.Errorf("a refused SetLabelsEach changed rules: %v, %v", after, err)
	}
}

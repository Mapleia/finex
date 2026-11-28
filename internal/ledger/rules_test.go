package ledger

import (
	"reflect"
	"testing"
)

func TestRulesRoundTrip(t *testing.T) {
	l := openTemp(t)
	want := []Rule{
		{Mode: Contains, Pattern: "  shop ", Category: "Food & Drink"},
		{Mode: Exact, Pattern: "PAYROLL ACME", Category: "Salary", Labels: []string{"Acme"}},
	}
	for i, r := range want {
		id, err := l.AddRule(r)
		if err != nil {
			t.Fatal(err)
		}
		want[i].ID = id
	}
	want[0].Pattern = "shop"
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

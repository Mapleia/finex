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

package appcore

import (
	"slices"
	"strings"
	"testing"

	"finex/internal/ledger"
)

func TestCoreSearchSpan(t *testing.T) {
	c := categorizeCore(t)
	ms, err := c.Search("SAMPLE cafe", "contains")
	if err != nil || len(ms) != 1 {
		t.Fatalf("Search = %d rows, err %v; want one", len(ms), err)
	}
	m := ms[0]
	if m.Hit == "" || !strings.EqualFold(m.Hit, "sample cafe") || m.Before+m.Hit+m.After != m.Description {
		t.Errorf("span = %q|%q|%q of %q; want Hit equal to the search text ignoring case, parts rejoining", m.Before, m.Hit, m.After, m.Description)
	}
	q, err := c.Queue()
	if err != nil || len(q) == 0 {
		t.Fatalf("Queue = %d rows, err %v", len(q), err)
	}
	for _, r := range q {
		if r.Before != "" || r.Hit != "" || r.After != "" {
			t.Errorf("queue row %d carries a span %q|%q|%q", r.ID, r.Before, r.Hit, r.After)
		}
	}
}

func TestCoreLabelsEmpty(t *testing.T) {
	c, _ := newTestCore(t)
	if got, err := c.Labels(); err != nil || got == nil || len(got) != 0 {
		t.Errorf("Labels() on an empty ledger = %#v, %v; want []string{}", got, err)
	}
}

func TestCoreLabels(t *testing.T) {
	c := categorizeCore(t)
	m := onlyMatch(t, c, "Sample Cafe")
	if _, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Labels: []string{"Cafe", "zeta", "Alpha"}}); err != nil {
		t.Fatal(err)
	}
	// Two rules use "cafe", so that spelling wins over the txn's "Cafe".
	for _, r := range []ledger.Rule{
		{Mode: ledger.Contains, Pattern: "one", Labels: []string{"cafe", "beta"}},
		{Mode: ledger.Contains, Pattern: "two", Labels: []string{"cafe"}},
	} {
		if _, err := c.led.AddRule(r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := c.Labels()
	if want := []string{"Alpha", "beta", "cafe", "zeta"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Labels() = %v, %v; want %v (txn and rule labels, case-folded, sorted)", got, err, want)
	}
}

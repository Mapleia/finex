package categorize

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"finex/internal/ledger"
)

func TestAddLabelsIgnoresCase(t *testing.T) {
	if got := addLabels([]string{"Home"}, []string{"home", "HOME", "Trip", "trip"}); !slices.Equal(got, []string{"Home", "Trip"}) {
		t.Errorf("addLabels = %v, want [Home Trip]", got)
	}
}

func TestCleanDedupesIgnoringCase(t *testing.T) {
	c, err := Change{Labels: []string{"Home", " home ", "TRIP", "trip"}}.clean(nil)
	if err != nil || !slices.Equal(c.Labels, []string{"Home", "TRIP"}) {
		t.Errorf("clean = %v, %v; want [Home TRIP]", c.Labels, err)
	}
}

// labelled sets labels on the one row whose description contains text.
func labelled(t *testing.T, led *ledger.Ledger, text string, labels ...string) ledger.Txn {
	t.Helper()
	x := find(t, led, text)
	if err := led.SetCategoryEach([]ledger.CategoryChange{{ID: x.ID, Category: x.Category, Labels: labels}}); err != nil {
		t.Fatal(err)
	}
	return find(t, led, text)
}

// exportRow marks the January row whose description contains text as exported.
func exportRow(t *testing.T, led *ledger.Ledger, text string) {
	t.Helper()
	if _, err := led.ConfirmBatch("wise-jan", []int64{find(t, led, text).ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}
}

func TestApplyStoresCanonicalSpelling(t *testing.T) {
	led := setup(t, time.Time{})
	labelled(t, led, "Sent money", "Home")
	labelled(t, led, "Wise Charges", "Home")
	labelled(t, led, "Refund from", "home")
	q := Query{Text: "12.34 CAD", Mode: ledger.Contains}
	if _, err := Apply(led, q, []int64{find(t, led, "12.34 CAD").ID}, Change{Labels: []string{"HOME"}}, true); err != nil {
		t.Fatal(err)
	}
	if got := find(t, led, "12.34 CAD").Labels; !slices.Equal(got, []string{"Home"}) {
		t.Errorf("row labels = %v, want the most used spelling [Home]", got)
	}
	rules, err := led.Rules()
	if err != nil || len(rules) != 1 || !slices.Equal(rules[0].Labels, []string{"Home"}) {
		t.Errorf("remembered rule = %v, %v; want labels [Home]", rules, err)
	}

	// A row already holding another spelling gets no case-duplicate.
	q = Query{Text: "Refund from", Mode: ledger.Contains}
	res, err := Apply(led, q, []int64{find(t, led, "Refund from").ID}, Change{Labels: []string{"Home"}}, false)
	if err != nil || res.Changed != 0 {
		t.Errorf("Apply = %+v, %v; want nothing changed", res, err)
	}
	if got := find(t, led, "Refund from").Labels; !slices.Equal(got, []string{"home"}) {
		t.Errorf("row labels = %v, want [home] untouched", got)
	}
}

func TestApplyRulesIgnoresLabelCase(t *testing.T) {
	led := setup(t, time.Time{})
	labelled(t, led, "Sent money", "Trip")
	labelled(t, led, "Wise Charges", "Trip")
	labelled(t, led, "Refund from", "trip")
	if _, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "Sample Cafe", Labels: []string{"trip"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyRules(led); err != nil {
		t.Fatal(err)
	}
	if got := find(t, led, "12.34 CAD").Labels; !slices.Equal(got, []string{"Trip"}) {
		t.Errorf("rule-applied labels = %v, want the most used spelling [Trip]", got)
	}
	if got := find(t, led, "Refund from").Labels; !slices.Equal(got, []string{"trip"}) {
		t.Errorf("row holding trip = %v, want no duplicate", got)
	}
}

func TestUsageCountsAcrossCase(t *testing.T) {
	led := setup(t, time.Time{})
	if got, err := Usage(led); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("Usage on an unlabelled ledger = %#v, %v; want empty, not nil", got, err)
	}
	labelled(t, led, "Sent money", "Home", "zeta")
	labelled(t, led, "Wise Charges", "Home")
	labelled(t, led, "12.34 CAD", "home", "HOME") // an old case-duplicate counts once
	exportRow(t, led, "12.34 CAD")
	if _, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "x", Labels: []string{"hOme", "Alpha"}}); err != nil {
		t.Fatal(err)
	}
	got, err := Usage(led)
	want := []LabelUse{
		{Name: "Alpha", Rules: 1},
		{Name: "Home", Rows: 3, Rules: 1, Exported: 1},
		{Name: "zeta", Rows: 1},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Usage = %+v, %v; want %+v", got, err, want)
	}
}

func TestRemoveLabel(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food")
	labelled(t, led, "Sent money", "Home", "Trip")
	labelled(t, led, "Refund from", "home")
	labelled(t, led, "12.34 CAD", "HOME")
	exportRow(t, led, "12.34 CAD")
	for _, r := range []ledger.Rule{
		{Mode: ledger.Contains, Pattern: "x", Labels: []string{"hoME", "Trip"}},
		{Mode: ledger.Contains, Pattern: "y", Labels: []string{"Home"}},                   // left empty: deleted
		{Mode: ledger.Contains, Pattern: "z", Category: "Food", Labels: []string{"home"}}, // keeps its category
	} {
		if _, err := led.AddRule(r); err != nil {
			t.Fatal(err)
		}
	}
	res, err := RemoveLabel(led, " home ")
	if want := (LabelChange{Rows: 3, InSpendee: 1, Rules: 2, RulesDeleted: 1}); err != nil || res != want {
		t.Fatalf("RemoveLabel = %+v, %v; want %+v", res, err, want)
	}
	if got := find(t, led, "Sent money").Labels; !slices.Equal(got, []string{"Trip"}) {
		t.Errorf("Sent money labels = %v, want [Trip]", got)
	}
	for _, text := range []string{"Refund from", "12.34 CAD"} {
		if got := find(t, led, text); len(got.Labels) != 0 {
			t.Errorf("%s labels = %v, want none", text, got.Labels)
		}
	}
	if x := find(t, led, "12.34 CAD"); x.BatchID == 0 {
		t.Error("the exported row lost its batch")
	}
	rules, err := led.Rules()
	if err != nil || len(rules) != 2 || rules[0].Pattern != "x" || !slices.Equal(rules[0].Labels, []string{"Trip"}) ||
		rules[1].Pattern != "z" || rules[1].Category != "Food" || len(rules[1].Labels) != 0 {
		t.Errorf("rules = %+v, %v; want x [Trip] and z Food with no labels", rules, err)
	}
	if spell, err := Spellings(led); err != nil || spell["home"] != "" {
		t.Errorf("Spellings after remove = %v, %v; want no home", spell, err)
	}
	for _, name := range []string{"", "  ", "home", "a,b"} {
		if _, err := RemoveLabel(led, name); err == nil {
			t.Errorf("RemoveLabel(%q) succeeded", name)
		}
	}
}

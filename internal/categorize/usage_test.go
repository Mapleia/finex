package categorize

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
)

func TestCategoryUsageCountsEveryListedCategory(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food", "Gifts", ledger.TransferCategory)
	ledgertest.SetCategory(t, led, find(t, led, "Sent money").ID, "Food")
	ledgertest.SetCategory(t, led, find(t, led, "12.34 CAD").ID, "Food")
	ledgertest.SetCategory(t, led, find(t, led, "Wise Charges").ID, ledger.TransferCategory)
	ledgertest.SetCategory(t, led, find(t, led, "Refund from").ID, "Food")
	if err := led.Hold([]int64{find(t, led, "Refund from").ID}); err != nil { // held keeps its category like an exported row
		t.Fatal(err)
	}
	exportRow(t, led, "12.34 CAD")
	if _, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "x", Category: "Food"}); err != nil {
		t.Fatal(err)
	}
	got, err := CategoryUsage(led)
	want := []Use{ // list order, a category with no rows still listed
		{Name: "Food", Rows: 3, Rules: 1, Exported: 2},
		{Name: "Gifts"},
		{Name: ledger.TransferCategory, Rows: 1},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("CategoryUsage = %+v, %v; want %+v", got, err, want)
	}
}

func TestCategoryUsageNeverNil(t *testing.T) {
	if got, err := CategoryUsage(setup(t, time.Time{})); err != nil || got == nil || len(got) != 0 {
		t.Errorf("CategoryUsage with no categories = %#v, %v; want empty, not nil", got, err)
	}
}

func TestRowsWith(t *testing.T) {
	led := setup(t, time.Time{})
	addCategories(t, led, "Food")
	ledgertest.SetCategory(t, led, find(t, led, "Sent money").ID, "Food")   // 2024-01-10
	ledgertest.SetCategory(t, led, find(t, led, "Wise Charges").ID, "Food") // 2024-01-05
	labelled(t, led, "12.34 CAD", "Home")
	labelled(t, led, "Refund from", "hOME")

	desc := func(ms []Match) (out []string) {
		for _, m := range ms {
			out = append(out, m.Txn.Description)
		}
		return out
	}
	ms, err := RowsWith(led, "category", " Food ")
	if err != nil || len(ms) != 2 || ms[0].Txn.Date.Before(ms[1].Txn.Date) || ms[0].Wallet != "Wise Jan" {
		t.Errorf("RowsWith(category Food) = %v, %v; want 2 rows, newest first, with the wallet", desc(ms), err)
	}
	if ms, err := RowsWith(led, "category", "food"); err != nil || len(ms) != 0 {
		t.Errorf("RowsWith(category food) = %d rows, %v; want none: category names are exact", len(ms), err)
	}
	ms, err = RowsWith(led, "label", "HOME")
	if err != nil || len(ms) != 2 || !slices.IsSortedFunc(ms, func(a, b Match) int { return b.Txn.Date.Compare(a.Txn.Date) }) {
		t.Errorf("RowsWith(label HOME) = %v, %v; want both spellings' rows, newest first", desc(ms), err)
	}
	for _, c := range []struct{ kind, name string }{{"rule", "Food"}, {"", "Food"}, {"category", ""}, {"label", "  "}} {
		if got, err := RowsWith(led, c.kind, c.name); err == nil || got != nil {
			t.Errorf("RowsWith(%q, %q) = %v, %v; want an error", c.kind, c.name, got, err)
		}
	}
}

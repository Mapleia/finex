package appcore

import (
	"slices"
	"testing"
	"time"
)

func TestCoreCategoryUsageAndRowsWith(t *testing.T) {
	c := categorizeCore(t)
	if got, err := c.CategoryUsage(); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("CategoryUsage with no categories = %#v, %v; want []UsageView{}", got, err)
	}
	if err := c.AddCategory("Food"); err != nil {
		t.Fatal(err)
	}
	m := onlyMatch(t, c, "Sample Cafe")
	if _, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Food", Labels: []string{"Home"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.led.ConfirmBatch("wise-jan", []int64{m.ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	if u, err := c.CategoryUsage(); err != nil || !slices.Equal(u, []UsageView{{Name: "Food", Rows: 1, Exported: 1}}) {
		t.Errorf("CategoryUsage = %+v, %v; want Food with 1 row, exported", u, err)
	}
	for _, kind := range []string{"category", "label"} {
		name := map[string]string{"category": "Food", "label": "home"}[kind]
		rows, err := c.RowsWith(kind, name)
		if err != nil || len(rows) != 1 {
			t.Fatalf("RowsWith(%s, %s) = %+v, %v; want one row", kind, name, rows, err)
		}
		r := rows[0]
		if r.Date != "2024-01-05" || r.Wallet != "Wise Jan" || r.Amount != "-12.34" || r.Category != "Food" ||
			!slices.Equal(r.Labels, []string{"Home"}) || r.Exported != c.cfg.Now().Format(time.DateOnly) {
			t.Errorf("RowsWith(%s) row = %+v; want the formatted cafe row with its export date", kind, r)
		}
	}
	if _, err := c.RowsWith("rule", "Food"); err == nil {
		t.Error("RowsWith of an unknown kind succeeded")
	}
	if rows, err := c.RowsWith("label", "nothing"); err != nil || rows == nil || len(rows) != 0 {
		t.Errorf("RowsWith of an unused label = %#v, %v; want []UsageRow{}", rows, err)
	}
}

package ledger

import (
	"reflect"
	"testing"
)

// TestDismissals: a dismissal is stored trimmed with an uppercase pattern,
// once; a blank pattern or category is refused by both; Undismiss removes it.
func TestDismissals(t *testing.T) {
	l := openTemp(t)
	list := func() []Dismissal {
		t.Helper()
		ds, err := l.Dismissals()
		if err != nil {
			t.Fatal(err)
		}
		return ds
	}
	if ds := list(); ds == nil || len(ds) != 0 {
		t.Fatalf("empty Dismissals = %#v, want non-nil empty", ds)
	}
	d := Dismissal{Pattern: " sample coffee ", Category: "Food & Drinks"}
	for range 2 {
		if err := l.Dismiss(d); err != nil {
			t.Fatal(err)
		}
	}
	if ds, want := list(), []Dismissal{{"SAMPLE COFFEE", "Food & Drinks"}}; !reflect.DeepEqual(ds, want) {
		t.Fatalf("Dismissals = %+v, want %+v", ds, want)
	}
	for _, bad := range []Dismissal{{" ", "Food & Drinks"}, {"COFFEE", " "}} {
		if err := l.Dismiss(bad); err == nil {
			t.Errorf("Dismiss(%+v) = nil, want an error", bad)
		}
		if err := l.Undismiss(bad); err == nil {
			t.Errorf("Undismiss(%+v) = nil, want an error", bad)
		}
	}
	if err := l.Undismiss(d); err != nil {
		t.Fatal(err)
	}
	if ds := list(); len(ds) != 0 {
		t.Errorf("after Undismiss = %+v, want none", ds)
	}
}

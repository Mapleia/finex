package ledger

import (
	"reflect"
	"testing"
)

// marksLedger holds stub-visa with one statement and other-visa with one,
// and returns the two statement ids.
func marksLedger(t *testing.T) (l *Ledger, visaSt, otherSt int64) {
	t.Helper()
	l = ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", nil), record("other-visa", nil))
	for _, acct := range []string{"stub-visa", "other-visa"} {
		sts, err := l.Statements(acct)
		if err != nil || len(sts) != 1 {
			t.Fatalf("Statements(%s) = %+v, %v", acct, sts, err)
		}
		if acct == "stub-visa" {
			visaSt = sts[0].ID
		} else {
			otherSt = sts[0].ID
		}
	}
	return l, visaSt, otherSt
}

func mustMarks(t *testing.T, l *Ledger, account string) []BackfillMark {
	t.Helper()
	ms, err := l.BackfillMarks(account)
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func TestAddBackfillMarkRefuses(t *testing.T) {
	l, visaSt, otherSt := marksLedger(t)
	if err := l.AddBackfillMark("stub-visa", BackfillMark{Kind: MarkNoOlder, StatementID: visaSt}); err != nil {
		t.Fatal(err)
	}
	jan, feb := day(2025, 1, 1), day(2025, 1, 31)
	for _, tc := range []struct {
		name, account string
		m             BackfillMark
	}{
		{"empty account", "", BackfillMark{Kind: MarkFirst, StatementID: visaSt}},
		{"unknown account", "no-such", BackfillMark{Kind: MarkUnavailable, From: jan, To: feb}},
		{"unknown kind", "stub-visa", BackfillMark{Kind: "later", StatementID: visaSt}},
		{"first without statement", "stub-visa", BackfillMark{Kind: MarkFirst}},
		{"first on another account's statement", "stub-visa", BackfillMark{Kind: MarkFirst, StatementID: otherSt}},
		{"no-older on unknown statement", "stub-visa", BackfillMark{Kind: MarkNoOlder, StatementID: 999}},
		{"first with dates", "stub-visa", BackfillMark{Kind: MarkFirst, StatementID: visaSt, From: jan, To: feb}},
		{"unavailable with statement", "stub-visa", BackfillMark{Kind: MarkUnavailable, StatementID: visaSt, From: jan, To: feb}},
		{"unavailable without From", "stub-visa", BackfillMark{Kind: MarkUnavailable, To: feb}},
		{"unavailable without To", "stub-visa", BackfillMark{Kind: MarkUnavailable, From: jan}},
		{"unavailable From after To", "stub-visa", BackfillMark{Kind: MarkUnavailable, From: feb, To: jan}},
		{"already marked", "stub-visa", BackfillMark{Kind: MarkNoOlder, StatementID: visaSt}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := l.AddBackfillMark(tc.account, tc.m); err == nil {
				t.Fatal("AddBackfillMark succeeded")
			}
			want := []BackfillMark{{Kind: MarkNoOlder, StatementID: visaSt}}
			if got := mustMarks(t, l, "stub-visa"); !reflect.DeepEqual(got, want) {
				t.Errorf("marks = %+v, want %+v", got, want)
			}
			if got := mustMarks(t, l, "other-visa"); got != nil {
				t.Errorf("other-visa marks = %+v", got)
			}
		})
	}
}

func TestBackfillMarksRoundTrip(t *testing.T) {
	l, visaSt, _ := marksLedger(t)
	want := []BackfillMark{
		{Kind: MarkFirst, StatementID: visaSt},
		{Kind: MarkNoOlder, StatementID: visaSt},
		{Kind: MarkUnavailable, From: day(2025, 1, 1), To: day(2025, 1, 31)},
	}
	for _, m := range want {
		if err := l.AddBackfillMark("stub-visa", m); err != nil {
			t.Fatal(err)
		}
	}
	if got := mustMarks(t, l, "stub-visa"); !reflect.DeepEqual(got, want) {
		t.Fatalf("marks = %+v, want %+v", got, want)
	}
	if err := l.RemoveBackfillMark("stub-visa", want[2]); err != nil {
		t.Fatal(err)
	}
	if got := mustMarks(t, l, "stub-visa"); !reflect.DeepEqual(got, want[:2]) {
		t.Errorf("after remove: %+v", got)
	}
	if err := l.RemoveBackfillMark("stub-visa", want[2]); err == nil {
		t.Error("removing a missing mark succeeded")
	}
}

func TestRemoveAccountDropsMarks(t *testing.T) {
	l, visaSt, _ := marksLedger(t)
	if err := l.AddBackfillMark("stub-visa", BackfillMark{Kind: MarkFirst, StatementID: visaSt}); err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveAccount("stub-visa"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := l.db.QueryRow(`SELECT COUNT(*) FROM backfill_marks`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d marks left, %v", n, err)
	}
}

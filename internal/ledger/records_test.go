package ledger

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func minor(m money.Minor) *money.Minor { return &m }

// ledgerWithAccounts opens a temp ledger holding "stub-visa" and "other-visa".
func ledgerWithAccounts(t *testing.T) *Ledger {
	t.Helper()
	l := openTemp(t)
	reg := stubRegistry()
	a := validAccount()
	if err := l.AddAccount(reg, a); err != nil {
		t.Fatal(err)
	}
	a.ID, a.Wallet, a.Match = "other-visa", "Other Visa", "9876"
	if err := l.AddAccount(reg, a); err != nil {
		t.Fatal(err)
	}
	return l
}

// threeTxns is a synthetic statement period with one FX row.
func threeTxns() []statement.Txn {
	return []statement.Txn{
		{Date: day(2026, 2, 3), Posted: day(2026, 2, 4), Amount: -1250, Description: "MAPLE GROCER", SourceID: "A1"},
		{Date: day(2026, 2, 5), Posted: day(2026, 2, 6), Amount: -2794, Description: "TOKYO NOODLE", SourceID: "A2",
			ForeignAmount: 3000, ForeignCurrency: "JPY", Rate: "0.009313"},
		{Date: day(2026, 2, 9), Amount: 5000, Description: "PAYMENT THANK YOU", SourceID: "A3"},
	}
}

func record(account string, txns []statement.Txn) StatementRecord {
	return StatementRecord{
		AccountID: account,
		IDMethod:  "content",
		St: statement.Statement{
			Account: "4321", Currency: "CAD", Kind: statement.Credit,
			From: day(2026, 2, 1), To: day(2026, 2, 28),
			Opening: minor(-10000), Closing: minor(-9044),
			Txns: txns,
		},
	}
}

func file(sha string) FileRecord {
	return FileRecord{SHA: sha, Name: sha + ".pdf", ParserID: "stub-pdf", IngestedAt: time.Date(2026, 3, 1, 9, 30, 0, 0, time.UTC)}
}

func mustIngest(t *testing.T, l *Ledger, f FileRecord, sts ...StatementRecord) IngestResult {
	t.Helper()
	res, err := l.Ingest(f, sts)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func mustTxns(t *testing.T, l *Ledger, account string) []Txn {
	t.Helper()
	txns, err := l.Txns(account)
	if err != nil {
		t.Fatal(err)
	}
	return txns
}

func TestIngestAndReadBack(t *testing.T) {
	l := ledgerWithAccounts(t)
	in := threeTxns()
	bal := money.Minor(-11250)
	in[0].Balance = &bal // checked at ingest, not stored

	res := mustIngest(t, l, file("f1"), record("stub-visa", in))
	if res != (IngestResult{New: 3}) {
		t.Errorf("result = %+v, want New 3", res)
	}

	f, ok, err := l.FileBySHA("f1")
	if err != nil || !ok {
		t.Fatalf("FileBySHA = %v, %v", ok, err)
	}
	if want := file("f1"); f.Name != want.Name || f.ParserID != want.ParserID || !f.IngestedAt.Equal(want.IngestedAt) {
		t.Errorf("file = %+v, want %+v", f, want)
	}

	sts, err := l.Statements("stub-visa")
	if err != nil || len(sts) != 1 {
		t.Fatalf("Statements = %v, %v", sts, err)
	}
	st := sts[0]
	if st.FileSHA != "f1" || st.AccountID != "stub-visa" || !st.From.Equal(day(2026, 2, 1)) || !st.To.Equal(day(2026, 2, 28)) ||
		*st.Opening != -10000 || *st.Closing != -9044 || st.Problems != nil || st.AcceptNote != "" {
		t.Errorf("statement = %+v", st)
	}

	got := mustTxns(t, l, "stub-visa")
	if len(got) != 3 {
		t.Fatalf("got %d txns, want 3", len(got))
	}
	for i, g := range got {
		w := threeTxns()[i]
		want := Txn{
			ID: g.ID, StatementID: st.ID, AccountID: "stub-visa", Position: i,
			Date: w.Date, Posted: w.Posted, Amount: w.Amount, Description: w.Description, SourceID: w.SourceID,
			ForeignAmount: w.ForeignAmount, ForeignCurrency: w.ForeignCurrency, Rate: w.Rate, Format: "stub-pdf",
		}
		if !reflect.DeepEqual(g, want) {
			t.Errorf("txn %d:\n got  %+v\n want %+v", i, g, want)
		}
	}
}

func TestStatementProblemsStored(t *testing.T) {
	l := ledgerWithAccounts(t)
	rec := record("stub-visa", threeTxns())
	rec.Problems = []string{"closing balance does not match"}
	mustIngest(t, l, file("f1"), rec)
	sts, err := l.Statements("stub-visa")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sts[0].Problems, rec.Problems) {
		t.Errorf("Problems = %q, want %q", sts[0].Problems, rec.Problems)
	}
}

func TestIngestOverlapCountsKnown(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))

	again := threeTxns()[1:]
	again = append(again, statement.Txn{Date: day(2026, 3, 2), Amount: -800, Description: "CORNER CAFE", SourceID: "A4"})
	res := mustIngest(t, l, file("f2"), record("stub-visa", again))
	if res != (IngestResult{New: 1, AlreadyKnown: 2}) {
		t.Errorf("result = %+v, want New 1, AlreadyKnown 2", res)
	}
	if n := len(mustTxns(t, l, "stub-visa")); n != 4 {
		t.Errorf("%d txns stored, want 4", n)
	}
}

func TestSourceIDsArePerAccount(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	res := mustIngest(t, l, file("f2"), record("other-visa", threeTxns()))
	if res != (IngestResult{New: 3}) {
		t.Errorf("result = %+v, want New 3", res)
	}
}

func TestIngestConflictingSourceID(t *testing.T) {
	tests := []struct {
		name   string
		change func(*statement.Txn)
	}{
		{"amount", func(x *statement.Txn) { x.Amount = -2795 }},
		{"date", func(x *statement.Txn) { x.Date = day(2026, 2, 6) }},
		{"description", func(x *statement.Txn) { x.Description = "TOKYO NOODLE BAR" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := ledgerWithAccounts(t)
			mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))

			// A new row first, so a partial write would show up.
			changed := threeTxns()[1]
			tt.change(&changed)
			second := []statement.Txn{{Date: day(2026, 3, 2), Amount: -800, Description: "CORNER CAFE", SourceID: "A4"}, changed}
			_, err := l.Ingest(file("f2"), []StatementRecord{record("stub-visa", second)})
			if !errors.Is(err, ErrConflict) {
				t.Fatalf("err = %v, want ErrConflict", err)
			}
			if !strings.Contains(err.Error(), `"A2"`) {
				t.Errorf("err = %v, want it to name the id", err)
			}
			if tt.name == "amount" && (!strings.Contains(err.Error(), "-27.94") || !strings.Contains(err.Error(), "-27.95")) {
				t.Errorf("err = %v, want both amounts", err)
			}

			if _, ok, err := l.FileBySHA("f2"); err != nil || ok {
				t.Errorf("FileBySHA(f2) = %v, %v; want false (rolled back)", ok, err)
			}
			if sts, _ := l.Statements("stub-visa"); len(sts) != 1 {
				t.Errorf("%d statements, want 1", len(sts))
			}
			if n := len(mustTxns(t, l, "stub-visa")); n != 3 {
				t.Errorf("%d txns, want 3 (nothing from f2)", n)
			}
		})
	}
}

func TestIngestUnknownAccountWritesNothing(t *testing.T) {
	l := ledgerWithAccounts(t)
	if _, err := l.Ingest(file("f1"), []StatementRecord{record("nope", threeTxns())}); err == nil {
		t.Fatal("Ingest for an unknown account succeeded")
	}
	if _, ok, _ := l.FileBySHA("f1"); ok {
		t.Error("file row kept after a failed ingest")
	}
}

func TestRowsWithoutIDKeyByPosition(t *testing.T) {
	l := ledgerWithAccounts(t)
	row := statement.Txn{Date: day(2026, 2, 3), Amount: -300, Description: "PARKING METER"}
	res := mustIngest(t, l, file("f1"), record("stub-visa", []statement.Txn{row, row}))
	if res != (IngestResult{New: 2}) {
		t.Errorf("result = %+v, want New 2", res)
	}
	got := mustTxns(t, l, "stub-visa")
	if len(got) != 2 || got[0].Position != 0 || got[1].Position != 1 {
		t.Errorf("txns = %+v, want both rows at positions 0 and 1", got)
	}
}

func TestAcceptNeedsNote(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	sts, _ := l.Statements("stub-visa")
	id := sts[0].ID

	if err := l.Accept(id, "  "); err == nil {
		t.Error("Accept with a blank note succeeded")
	}
	if err := l.Accept(id+100, "fine"); err == nil {
		t.Error("Accept of an unknown statement succeeded")
	}
	if err := l.Accept(id, "bank fee printed twice"); err != nil {
		t.Fatal(err)
	}
	sts, _ = l.Statements("stub-visa")
	if sts[0].AcceptNote != "bank fee printed twice" {
		t.Errorf("AcceptNote = %q", sts[0].AcceptNote)
	}
}

func TestConfirmBatch(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	mustIngest(t, l, file("f2"), record("other-visa", threeTxns()))
	txns := mustTxns(t, l, "stub-visa")
	other := mustTxns(t, l, "other-visa")

	if ok, err := l.HasBatch("stub-visa"); err != nil || ok {
		t.Fatalf("HasBatch before = %v, %v", ok, err)
	}
	if _, ok, err := l.ExportAnchor("stub-visa"); err != nil || ok {
		t.Fatalf("ExportAnchor before = %v, %v", ok, err)
	}
	if _, ok, err := l.ExportOpening("stub-visa"); err != nil || ok {
		t.Fatalf("ExportOpening before = %v, %v", ok, err)
	}

	at := time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)
	if _, err := l.ConfirmBatch("stub-visa", []int64{txns[2].ID}, minor(-10000), time.Time{}, at); err == nil {
		t.Fatal("first batch without an anchor succeeded")
	}
	assertBatchCount(t, l, 0)
	batch, err := l.ConfirmBatch("stub-visa", []int64{txns[2].ID, txns[1].ID}, minor(-10000), day(2026, 2, 1), at)
	if err != nil {
		t.Fatal(err)
	}
	if batch == 0 {
		t.Fatal("batch id is 0")
	}
	got := mustTxns(t, l, "stub-visa")
	if got[0].BatchID != 0 || got[1].BatchID != batch || got[2].BatchID != batch {
		t.Errorf("batch ids = %d %d %d, want 0 %d %d", got[0].BatchID, got[1].BatchID, got[2].BatchID, batch, batch)
	}
	if ok, err := l.HasBatch("stub-visa"); err != nil || !ok {
		t.Errorf("HasBatch after = %v, %v", ok, err)
	}
	if ok, _ := l.HasBatch("other-visa"); ok {
		t.Error("HasBatch(other-visa) is true")
	}
	anchor, ok, err := l.ExportAnchor("stub-visa")
	if err != nil || !ok || !anchor.Equal(day(2026, 2, 1)) {
		t.Errorf("ExportAnchor = %v, %v, %v; want 2026-02-01", anchor, ok, err)
	}
	if m, ok, err := l.ExportOpening("stub-visa"); err != nil || !ok || m != -10000 {
		t.Errorf("ExportOpening = %v, %v, %v; want -10000", m, ok, err)
	}

	t.Run("same id again", func(t *testing.T) {
		if _, err := l.ConfirmBatch("stub-visa", []int64{txns[0].ID, txns[1].ID}, nil, time.Time{}, at); err == nil {
			t.Fatal("confirming an exported row succeeded")
		}
		if got := mustTxns(t, l, "stub-visa"); got[0].BatchID != 0 {
			t.Error("the unexported row was written by the failed batch")
		}
		assertBatchCount(t, l, 1)
	})
	t.Run("another account's id", func(t *testing.T) {
		if _, err := l.ConfirmBatch("stub-visa", []int64{other[0].ID}, nil, time.Time{}, at); err == nil {
			t.Fatal("confirming another account's row succeeded")
		}
		if got := mustTxns(t, l, "other-visa"); got[0].BatchID != 0 {
			t.Error("the other account's row was written")
		}
		assertBatchCount(t, l, 1)
	})
	t.Run("later batch keeps the first anchor", func(t *testing.T) {
		if _, err := l.ConfirmBatch("stub-visa", []int64{txns[0].ID}, nil, time.Time{}, at); err != nil {
			t.Fatal(err)
		}
		if a, _, err := l.ExportAnchor("stub-visa"); err != nil || !a.Equal(day(2026, 2, 1)) {
			t.Errorf("ExportAnchor = %v, %v; want 2026-02-01", a, err)
		}
	})
}

func assertBatchCount(t *testing.T, l *Ledger, want int) {
	t.Helper()
	var n int
	if err := l.db.QueryRow(`SELECT count(*) FROM batches`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != want {
		t.Errorf("%d batches, want %d", n, want)
	}
}

func TestConfirmBatchNeedsTransactions(t *testing.T) {
	l := ledgerWithAccounts(t)
	at := time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)
	if _, err := l.ConfirmBatch("stub-visa", nil, minor(-10000), day(2026, 2, 1), at); err == nil {
		t.Fatal("ConfirmBatch with no transactions succeeded")
	}
	if ok, err := l.HasBatch("stub-visa"); err != nil || ok {
		t.Errorf("HasBatch = %v, %v; want false", ok, err)
	}
	assertBatchCount(t, l, 0)
}

func TestConfirmBatchRepeatedID(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	id := mustTxns(t, l, "stub-visa")[0].ID
	_, err := l.ConfirmBatch("stub-visa", []int64{id, id}, nil, day(2026, 2, 1), time.Now())
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("err = %v, want one saying the id is listed more than once", err)
	}
	assertBatchCount(t, l, 0)
}

func TestIngestSameFileTwice(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	_, err := l.Ingest(file("f1"), []StatementRecord{record("stub-visa", threeTxns())})
	if err == nil || !strings.Contains(err.Error(), "already ingested") {
		t.Fatalf("err = %v, want one saying the file is already ingested", err)
	}
}

func TestIngestRepeatedSourceIDInOneFile(t *testing.T) {
	l := ledgerWithAccounts(t)
	row := statement.Txn{Date: day(2026, 2, 3), Amount: -300, Description: "PARKING METER", SourceID: "P1"}
	_, err := l.Ingest(file("f1"), []StatementRecord{record("stub-visa", []statement.Txn{row, row})})
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), `"P1"`) {
		t.Fatalf("err = %v, want ErrConflict naming P1", err)
	}
	if n := len(mustTxns(t, l, "stub-visa")); n != 0 {
		t.Errorf("%d txns stored, want 0", n)
	}
}

func TestIngestAllAlreadyKnown(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	res := mustIngest(t, l, file("f2"), record("stub-visa", threeTxns()))
	if res != (IngestResult{AlreadyKnown: 3}) {
		t.Errorf("result = %+v, want AlreadyKnown 3", res)
	}
	if n := len(mustTxns(t, l, "stub-visa")); n != 3 {
		t.Errorf("%d txns stored, want 3", n)
	}
	sts, err := l.Statements("stub-visa")
	if err != nil || len(sts) != 2 || sts[1].FileSHA != "f2" {
		t.Errorf("statements = %+v, %v; want the second file's statement stored", sts, err)
	}
}

func TestIngestRejectsBlankIDMethod(t *testing.T) {
	l := ledgerWithAccounts(t)
	rec := record("stub-visa", threeTxns())
	rec.IDMethod = ""
	if _, err := l.Ingest(file("f1"), []StatementRecord{rec}); err == nil || !strings.Contains(err.Error(), "IDMethod") {
		t.Fatalf("Ingest with blank IDMethod error = %v, want one naming IDMethod", err)
	}
	if _, ok, _ := l.FileBySHA("f1"); ok {
		t.Error("file stored after a refused ingest")
	}
}

func TestSetCategoryEach(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	txns := mustTxns(t, l, "stub-visa")
	setCat(t, l, txns[2].ID, "Income")
	err := l.SetCategoryEach([]CategoryChange{
		{ID: txns[0].ID, Category: "Food", Labels: []string{"Home"}},
		{ID: txns[1].ID, Category: "Food", Labels: []string{"Trip"}},
		{ID: txns[2].ID, Category: ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := mustTxns(t, l, "stub-visa")
	if got[0].Category != "Food" || !reflect.DeepEqual(got[0].Labels, []string{"Home"}) ||
		got[1].Category != "Food" || !reflect.DeepEqual(got[1].Labels, []string{"Trip"}) ||
		got[2].Category != "" || got[2].Labels != nil {
		t.Fatalf("after SetCategoryEach: %+v", got)
	}
	err = l.SetCategoryEach([]CategoryChange{
		{ID: txns[0].ID, Category: "Rent"},
		{ID: txns[2].ID + 100, Category: "Rent"},
	})
	if err == nil {
		t.Error("SetCategoryEach with an unknown id succeeded")
	}
	if !reflect.DeepEqual(mustTxns(t, l, "stub-visa"), got) {
		t.Error("a refused SetCategoryEach changed rows")
	}
	if err := l.SetCategoryEach(nil); err == nil {
		t.Error("SetCategoryEach of an empty list succeeded")
	}
}

func TestRemoveAccountFreesFiles(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	if err := l.RemoveAccount("stub-visa"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := l.Account("stub-visa"); ok {
		t.Error("account still stored")
	}
	if sts, err := l.Statements("stub-visa"); err != nil || len(sts) != 0 {
		t.Errorf("statements = %v, %v", sts, err)
	}
	if n := len(mustTxns(t, l, "stub-visa")); n != 0 {
		t.Errorf("%d txns left", n)
	}
	if _, ok, _ := l.FileBySHA("f1"); ok {
		t.Error("file record left with no statement")
	}
	if err := l.AddAccount(stubRegistry(), validAccount()); err != nil {
		t.Fatal(err)
	}
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
}

func TestRemoveAccountKeepsSharedFile(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()), record("other-visa", threeTxns()))
	if err := l.RemoveAccount("stub-visa"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := l.FileBySHA("f1"); !ok {
		t.Error("shared file record deleted")
	}
	if n := len(mustTxns(t, l, "other-visa")); n != 3 {
		t.Errorf("other-visa has %d txns, want 3", n)
	}
	if sts, _ := l.Statements("other-visa"); len(sts) != 1 {
		t.Errorf("other-visa has %d statements, want 1", len(sts))
	}
}

func TestRemoveAccountAfterExport(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	if _, err := l.ConfirmBatch("stub-visa", []int64{mustTxns(t, l, "stub-visa")[0].ID}, nil, day(2026, 2, 1), day(2026, 3, 1)); err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveAccount("stub-visa"); err == nil || !strings.Contains(err.Error(), "exported") {
		t.Fatalf("RemoveAccount after export error = %v, want a refusal", err)
	}
	if _, ok, _ := l.Account("stub-visa"); !ok {
		t.Error("account deleted")
	}
	if n := len(mustTxns(t, l, "stub-visa")); n != 3 {
		t.Errorf("%d txns left, want 3", n)
	}
	if _, ok, _ := l.FileBySHA("f1"); !ok {
		t.Error("file deleted")
	}
	for _, id := range []string{"", "nope"} {
		if err := l.RemoveAccount(id); err == nil {
			t.Errorf("RemoveAccount(%q) succeeded", id)
		}
	}
}

// TestConfirmBatchSweepsRowsBeforeAnchor: rows stored after the first build
// but posted (or, with no posting date, dated) before its anchor are already
// inside the exported opening, so the first batch marks them exported too.
func TestConfirmBatchSweepsRowsBeforeAnchor(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("feb"), record("stub-visa", threeTxns()))
	feb := mustTxns(t, l, "stub-visa")
	jan := record("stub-visa", []statement.Txn{
		{Date: day(2026, 1, 28), Posted: day(2026, 1, 30), Amount: -700, Description: "POSTED BEFORE", SourceID: "J1"},
		{Date: day(2026, 1, 29), Amount: -300, Description: "DATED BEFORE", SourceID: "J2"},
		{Date: day(2026, 1, 31), Posted: day(2026, 2, 1), Amount: -100, Description: "POSTED ON ANCHOR", SourceID: "J3"},
	})
	jan.St.From, jan.St.To = day(2026, 1, 1), day(2026, 1, 31)
	other := jan
	other.AccountID = "other-visa"
	mustIngest(t, l, file("jan"), jan, other)

	at := time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)
	ids := []int64{feb[0].ID, feb[1].ID, feb[2].ID}
	batch, err := l.ConfirmBatch("stub-visa", ids, minor(-10000), day(2026, 2, 1), at)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"A1": batch, "A2": batch, "A3": batch, "J1": batch, "J2": batch, "J3": 0}
	for _, x := range mustTxns(t, l, "stub-visa") {
		if x.BatchID != want[x.SourceID] {
			t.Errorf("%s batch = %d, want %d", x.SourceID, x.BatchID, want[x.SourceID])
		}
	}
	for _, x := range mustTxns(t, l, "other-visa") {
		if x.BatchID != 0 {
			t.Errorf("other-visa %s was marked exported", x.SourceID)
		}
	}

	t.Run("later batch sweeps nothing", func(t *testing.T) {
		late := record("stub-visa", []statement.Txn{
			{Date: day(2026, 1, 15), Amount: -50, Description: "LATE", SourceID: "J4"},
		})
		mustIngest(t, l, file("late"), late)
		var j3 int64
		for _, x := range mustTxns(t, l, "stub-visa") {
			if x.SourceID == "J3" {
				j3 = x.ID
			}
		}
		if _, err := l.ConfirmBatch("stub-visa", []int64{j3}, nil, time.Time{}, at); err != nil {
			t.Fatal(err)
		}
		for _, x := range mustTxns(t, l, "stub-visa") {
			if x.SourceID == "J4" && x.BatchID != 0 {
				t.Error("a later batch marked a row before the anchor")
			}
		}
	})
}

func TestStatementFilesAndBatchDates(t *testing.T) {
	l := ledgerWithAccounts(t)
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()), record("other-visa", threeTxns()))
	sts, err := l.Statements("stub-visa")
	if err != nil || len(sts) != 1 {
		t.Fatalf("Statements = %d, %v", len(sts), err)
	}
	files, err := l.StatementFiles("stub-visa")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int64]StatementFile{sts[0].ID: {SHA: "f1", Name: "f1.pdf", Statements: 2, Rows: 6}}; !reflect.DeepEqual(files, want) {
		t.Errorf("StatementFiles = %v, want %v", files, want)
	}
	if none, err := l.StatementFiles("nobody"); err != nil || len(none) != 0 {
		t.Errorf("StatementFiles(nobody) = %v, %v; want empty", none, err)
	}

	txns := mustTxns(t, l, "stub-visa")
	at := time.Date(2026, 3, 5, 23, 30, 0, 0, time.UTC)
	batch, err := l.ConfirmBatch("stub-visa", []int64{txns[1].ID}, nil, day(2026, 2, 1), at)
	if err != nil {
		t.Fatal(err)
	}
	dates, err := l.BatchDates("stub-visa")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := dates[batch]; len(dates) != 1 || !ok || !got.Equal(at) {
		t.Errorf("BatchDates = %v, want {%d: %v}", dates, batch, at)
	}
	if other, err := l.BatchDates("other-visa"); err != nil || len(other) != 0 {
		t.Errorf("BatchDates(other-visa) = %v, %v; want empty", other, err)
	}
}

// TestEmptyReadsNilSlicesEmptyMaps pins the empty-ledger results: list reads
// return nil, map reads return a non-nil empty map.
func TestEmptyReadsNilSlicesEmptyMaps(t *testing.T) {
	l := openTemp(t)
	slices := map[string]func() (bool, error){
		"Accounts":       func() (bool, error) { v, err := l.Accounts(); return v == nil, err },
		"Categories":     func() (bool, error) { v, err := l.Categories(); return v == nil, err },
		"MirrorRefusals": func() (bool, error) { v, err := l.MirrorRefusals(); return v == nil, err },
		"Pairs":          func() (bool, error) { v, err := l.Pairs(); return v == nil, err },
		"PairRules":      func() (bool, error) { v, err := l.PairRules(); return v == nil, err },
		"Rules":          func() (bool, error) { v, err := l.Rules(); return v == nil, err },
		"Statements":     func() (bool, error) { v, err := l.Statements("none"); return v == nil, err },
		"Txns":           func() (bool, error) { v, err := l.Txns("none"); return v == nil, err },
	}
	maps := map[string]func() (bool, error){
		"PairPartners":   func() (bool, error) { v, err := l.PairPartners("none"); return v != nil && len(v) == 0, err },
		"Labels":         func() (bool, error) { v, err := l.Labels(); return v != nil && len(v) == 0, err },
		"StatementFiles": func() (bool, error) { v, err := l.StatementFiles("none"); return v != nil && len(v) == 0, err },
		"BatchDates":     func() (bool, error) { v, err := l.BatchDates("none"); return v != nil && len(v) == 0, err },
	}
	for _, set := range []map[string]func() (bool, error){slices, maps} {
		for name, read := range set {
			if ok, err := read(); err != nil || !ok {
				t.Errorf("%s on an empty ledger: ok=%v err=%v", name, ok, err)
			}
		}
	}
}

func TestFileSHA(t *testing.T) {
	// SHA-256 of "abc", a published test vector.
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := FileSHA([]byte("abc")); got != want {
		t.Errorf("FileSHA = %q, want %q", got, want)
	}
}

func TestResetExports(t *testing.T) {
	l := pairLedger(t)
	a := addRow(t, l, "chq", day(2024, 6, 3), -1000, "SAMPLE ONE", "")
	b := addRow(t, l, "chq", day(2024, 6, 10), -2000, "SAMPLE TWO", "")
	held := addRow(t, l, "chq", day(2024, 6, 20), -3000, "SAMPLE THREE", "")
	out, in := visaPayment(t, l)
	if err := l.AddCategories("Food"); err != nil {
		t.Fatal(err)
	}
	setCat(t, l, a, "Food", "tag")
	if _, err := l.AddRule(Rule{Mode: Contains, Pattern: "SAMPLE", Category: "Food"}); err != nil {
		t.Fatal(err)
	}
	if err := l.AddPairs([]NewPair{{OutID: out, InID: in, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	opening := money.Minor(5000)
	if _, err := l.ConfirmBatch("chq", []int64{a}, &opening, day(2024, 6, 1), day(2024, 7, 1)); err != nil {
		t.Fatal(err)
	}
	export(t, l, b)
	if err := l.Hold([]int64{held}); err != nil {
		t.Fatal(err)
	}
	// unexported strips the export state from txns, the only thing a reset may change.
	unexported := func(xs []Txn) []Txn {
		xs = slices.Clone(xs)
		for i := range xs {
			xs[i].BatchID, xs[i].Held = 0, false
		}
		return xs
	}
	snap := func() (txns []Txn, rest []any) {
		for _, read := range []func() (any, error){
			func() (any, error) { return l.Rules() },
			func() (any, error) { return l.Pairs() },
			func() (any, error) { return l.Categories() },
			func() (any, error) { return l.Labels() },
			func() (any, error) { return l.Statements("chq") },
		} {
			v, err := read()
			if err != nil {
				t.Fatal(err)
			}
			rest = append(rest, v)
		}
		return mustTxns(t, l, "chq"), rest
	}
	wantTxns, wantRest := snap()

	if err := l.ResetExports(); err != nil {
		t.Fatal(err)
	}

	if has, err := l.HasBatch("chq"); err != nil || has {
		t.Errorf("HasBatch = %v, %v; want false", has, err)
	}
	if _, found, err := l.ExportAnchor("chq"); err != nil || found {
		t.Errorf("ExportAnchor found = %v, %v; want not found", found, err)
	}
	gotTxns, gotRest := snap()
	for _, x := range gotTxns {
		if x.BatchID != 0 || x.Held {
			t.Errorf("txn %d still has batch %d, held %v", x.ID, x.BatchID, x.Held)
		}
	}
	if !reflect.DeepEqual(gotTxns, unexported(wantTxns)) {
		t.Errorf("txns changed beyond export state:\n got %+v\nwant %+v", gotTxns, unexported(wantTxns))
	}
	if !reflect.DeepEqual(gotRest, wantRest) {
		t.Errorf("rules, pairs, categories, labels or statements changed:\n got %v\nwant %v", gotRest, wantRest)
	}
}

func TestResetExportsEmpty(t *testing.T) {
	if err := pairLedger(t).ResetExports(); err != nil {
		t.Errorf("ResetExports with no batches = %v, want nil", err)
	}
}

// twoStatementFile ingests file "two" into pairLedger's l: a chq statement
// with a payment, a GIC purchase and a plain row, and a visa statement with a
// refund. It returns the rows in that order.
func twoStatementFile(t *testing.T, l *Ledger) (payment, gic, plain, refund int64) {
	t.Helper()
	d := day(2024, 6, 3)
	chq := StatementRecord{AccountID: "chq", IDMethod: "content", St: statement.Statement{Currency: "CAD", Kind: statement.Chequing, From: d, To: d,
		Txns: []statement.Txn{
			{Date: d, Amount: -35000, Description: "PAYMENT SAMPLE VISA"},
			{Date: d, Amount: -50000, Description: "SAMPLE GIC PURCHASE"},
			{Date: d, Amount: -100, Description: "SAMPLE SHOP"},
		}}}
	visa := StatementRecord{AccountID: "visa", IDMethod: "content", St: statement.Statement{Currency: "CAD", Kind: statement.Credit, From: d, To: d,
		Txns: []statement.Txn{{Date: d, Amount: 100, Description: "SAMPLE REFUND"}}}}
	mustIngest(t, l, FileRecord{SHA: "two", Name: "two.csv", ParserID: "sample-csv", IngestedAt: d}, chq, visa)
	c, v := mustTxns(t, l, "chq"), mustTxns(t, l, "visa")
	return c[0].ID, c[1].ID, c[2].ID, v[0].ID
}

// RemoveFile deletes the file's statements, rows, notes, marks, pairs,
// mirror rows and refusals, and leaves every other file, rule and category.
func TestRemoveFile(t *testing.T) {
	l := pairLedger(t)
	payment, gic, plain, refund := twoStatementFile(t, l)
	other := addRow(t, l, "visa", day(2024, 6, 4), 35000, "SAMPLE PAYMENT RECEIVED", "")
	keep := addRow(t, l, "chq", day(2024, 6, 9), -700, "SAMPLE GROCER", "")
	if err := l.AddPairs([]NewPair{{OutID: payment, InID: other, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	if _, err := l.AddMirrorRows("gic", []int64{gic}, &PairRule{AccountID: "chq", Mode: Contains, Pattern: "SAMPLE GIC", OtherAccountID: "gic"}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := l.db.Exec(`INSERT INTO mirror_refusals (txn_id, account_id) VALUES (?, 'gic')`, plain); err != nil {
		t.Fatal(err)
	}
	if err := l.AddCategories("Food"); err != nil {
		t.Fatal(err)
	}
	setCat(t, l, refund, "Food")
	setCat(t, l, keep, "Food", "weekly")
	sts, _ := l.Statements("chq")
	if err := l.AddBackfillMark("chq", BackfillMark{Kind: MarkFirst, StatementID: sts[0].ID}); err != nil {
		t.Fatal(err)
	}
	vsts, _ := l.Statements("visa")
	if err := l.Accept(vsts[0].ID, "sample note"); err != nil {
		t.Fatal(err)
	}
	cats, rules := mustCategories(t, l), mustPairRules(t, l)

	got, err := l.RemoveFile("two")
	if err != nil {
		t.Fatal(err)
	}
	if want := (RemovedFile{Name: "two.csv", Statements: 2, Rows: 4}); got != want {
		t.Errorf("RemoveFile = %+v, want %+v", got, want)
	}
	if _, ok, _ := l.FileBySHA("two"); ok {
		t.Error("file record kept")
	}
	for acct, want := range map[string]int{"chq": 1, "visa": 1, "gic": 0} {
		if sts, _ := l.Statements(acct); len(sts) != want {
			t.Errorf("%s has %d statements, want %d", acct, len(sts), want)
		}
	}
	if x := row(t, l, other); x.Category != "" {
		t.Errorf("the other side keeps Category %q", x.Category)
	}
	if x := row(t, l, keep); x.Category != "Food" || !slices.Equal(x.Labels, []string{"weekly"}) {
		t.Errorf("an untouched row became %q %v", x.Category, x.Labels)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v", ps)
	}
	if refs := mustRefusals(t, l); len(refs) != 0 {
		t.Errorf("MirrorRefusals = %+v", refs)
	}
	if marks, _ := l.BackfillMarks("chq"); len(marks) != 0 {
		t.Errorf("BackfillMarks = %+v", marks)
	}
	if c, r := mustCategories(t, l), mustPairRules(t, l); !slices.Equal(c, cats) || !reflect.DeepEqual(r, rules) {
		t.Errorf("categories %v and pair rules %+v changed", c, r)
	}
	// The file can be imported again.
	twoStatementFile(t, l)
}

func mustPairRules(t *testing.T, l *Ledger) []PairRule {
	t.Helper()
	r, err := l.PairRules()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// RemoveFile refuses, writing nothing, an empty or unknown SHA, a mirrored
// wallet's generated file, and a file with an exported or held row or one
// mirrored into an exported or held row.
func TestRemoveFileRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		setup      func(l *Ledger, gic, gen int64) string // returns the SHA to remove
	}{
		{"empty", "no file", func(*Ledger, int64, int64) string { return "" }},
		{"unknown", "not imported", func(*Ledger, int64, int64) string { return "nope" }},
		{"mirror file", "Transfers", func(l *Ledger, _, gen int64) string {
			var sha string
			if err := l.db.QueryRow(`SELECT s.file_sha FROM txns t JOIN statements s ON s.id = t.statement_id WHERE t.id=?`, gen).Scan(&sha); err != nil {
				t.Fatal(err)
			}
			return sha
		}},
		{"exported row", "Reset export history", func(l *Ledger, _, _ int64) string { export(t, l, mustTxns(t, l, "visa")[0].ID); return "two" }},
		{"held row", "Reset export history", func(l *Ledger, gic, _ int64) string {
			if err := l.Hold([]int64{gic}); err != nil {
				t.Fatal(err)
			}
			return "two"
		}},
		{"exported mirror", `"Wallet gic"`, func(l *Ledger, _, gen int64) string { export(t, l, gen); return "two" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := pairLedger(t)
			_, gic, _, _ := twoStatementFile(t, l)
			if _, err := l.AddMirrorRows("gic", []int64{gic}, nil, at); err != nil {
				t.Fatal(err)
			}
			sha := tc.setup(l, gic, mustTxns(t, l, "gic")[0].ID)
			if _, err := l.RemoveFile(sha); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("RemoveFile(%q) error = %v, want one containing %q", sha, err, tc.want)
			}
			if n := len(mustTxns(t, l, "chq")) + len(mustTxns(t, l, "visa")) + len(mustTxns(t, l, "gic")); n != 5 {
				t.Errorf("%d rows left, want all 5", n)
			}
			if ps := mustPairs(t, l); len(ps) != 1 {
				t.Errorf("Pairs = %+v, want the mirror pair kept", ps)
			}
		})
	}
}

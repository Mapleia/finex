package appcore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ingest"
	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/statement"
)

// rbcAccount is the account the PDF fake's apr.txt statement (card 4321, CAD) matches.
var rbcAccount = ledger.Account{ID: "rbc-visa", Institution: "RBC", Kind: statement.Credit,
	Formats: []string{"rbc-visa-pdf"}, Currency: "CAD", Wallet: "RBC Visa", Match: "4321"}

// writePDFs writes n made-up files with distinct bytes and returns their
// paths. The i-th is named names[i] when given, else statement-<i+1>.pdf. A
// .pdf file starts "%PDF", so the PDF fake reads it; others don't.
func writePDFs(t *testing.T, n int, names ...string) []string {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for i := range n {
		name := fmt.Sprintf("statement-%d.pdf", i+1)
		if i < len(names) {
			name = names[i]
		}
		p, kind := filepath.Join(dir, name), "file"
		if filepath.Ext(name) == ".pdf" {
			kind = "%PDF-fake"
		}
		if err := os.WriteFile(p, fmt.Appendf(nil, "%s-%d", kind, i+1), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

// copyBytes makes the file at to hold the bytes of the file at from.
func copyBytes(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err == nil {
		err = os.WriteFile(to, data, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// pendingBySHA returns the entries of PendingFiles with that SHA.
func pendingBySHA(c *Core, sha string) []FileView {
	var out []FileView
	for _, v := range c.PendingFiles() {
		if v.SHA == sha {
			out = append(out, v)
		}
	}
	return out
}

// commitOne drops one file, commits it and returns its view. The file must be
// read as one of statuses ("balanced" when none is given).
func commitOne(t *testing.T, c *Core, path string, statuses ...string) FileView {
	t.Helper()
	if len(statuses) == 0 {
		statuses = []string{"balanced"}
	}
	v := c.AddFiles([]string{path})[0]
	if !slices.Contains(statuses, v.Status) {
		t.Fatalf("status %q (%s), want one of %v", v.Status, v.Message, statuses)
	}
	got, err := c.CommitFile(v.SHA)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAddFilesBalanced(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	views := c.AddFiles(writePDFs(t, 1))
	if len(views) != 1 {
		t.Fatalf("got %d views, want 1", len(views))
	}
	v := views[0]
	if v.Status != "balanced" || v.Name != "statement-1.pdf" || v.Parser != "RBC PDF" || v.SHA == "" {
		t.Fatalf("view = %+v, want a balanced RBC PDF", v)
	}
	if len(v.Statements) != 1 {
		t.Fatalf("got %d statements, want 1", len(v.Statements))
	}
	st := v.Statements[0]
	if st.AccountID != "rbc-visa" || st.Account == "" || st.Rows == 0 || st.From == "" || st.Opening == "" {
		t.Errorf("statement = %+v, want rbc-visa", st)
	}
	if len(st.Candidates) != 1 || st.Candidates[0] != (Choice{"rbc-visa", "RBC Visa"}) {
		t.Errorf("Candidates = %+v", st.Candidates)
	}
	if got := pendingBySHA(c, v.SHA); len(got) != 1 {
		t.Errorf("PendingFiles has %d entries for the file, want 1", len(got))
	}
}

// gatePDF makes the PDF reader signal started, then wait for release or the
// read's end before answering.
func gatePDF(started chan<- struct{}, release <-chan struct{}) func(*Config) {
	return func(cfg *Config) {
		pdf := cfg.PDF
		cfg.PDF = func(ctx context.Context, data []byte, mode string) (string, error) {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			return pdf(ctx, data, mode)
		}
	}
}

// waitStarted waits for n reads to start.
func waitStarted(t *testing.T, started <-chan struct{}, n int) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for range n {
		select {
		case <-started:
		case <-deadline:
			t.Fatalf("fewer than %d reads started within 2 s", n)
		}
	}
}

// TestAddFilesExtractsAtMostFour: four reads run at once, across all calls.
func TestAddFilesExtractsAtMostFour(t *testing.T) {
	started, release := make(chan struct{}, 100), make(chan struct{})
	c, _ := newTestCore(t, gatePDF(started, release))
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 8)
	first, second := make(chan []FileView), make(chan []FileView)
	go func() { first <- c.AddFiles(p[:4]) }()
	waitStarted(t, started, 4)
	go func() { second <- c.AddFiles(p[4:]) }()
	select {
	case <-started:
		t.Fatal("a 5th extraction started while 4 were running")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	views := append(<-first, <-second...)
	if len(views) != 8 {
		t.Fatalf("got %d views, want 8", len(views))
	}
	for i, v := range views {
		if want := fmt.Sprintf("statement-%d.pdf", i+1); v.Name != want || v.Status != "balanced" {
			t.Errorf("views[%d] = %s %s, want %s balanced", i, v.Name, v.Status, want)
		}
	}
}

// TestReadingEntry checks that a file being read holds no lock other calls
// need, and that it can't be edited, committed, retried or discarded.
func TestReadingEntry(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	c, rec := newTestCore(t, gatePDF(started, release))
	addTestAccount(t, c, rbcAccount)
	done := make(chan []FileView)
	go func() { done <- c.AddFiles(writePDFs(t, 1)) }()
	waitStarted(t, started, 1)

	answered := make(chan struct{})
	go func() { c.Accounts(); close(answered) }()
	select {
	case <-answered:
	case <-time.After(2 * time.Second):
		t.Fatal("Accounts waited for the read")
	}
	list := c.PendingFiles()
	if len(list) != 1 || list[0].Status != "reading" || list[0].Name != "statement-1.pdf" || list[0].ID == "" {
		t.Fatalf("list = %+v, want one reading entry", list)
	}
	v := list[0]
	refusals := map[string]error{"edit": nil, "commit": nil, "retry": nil, "discard": c.DiscardFile(v.ID)}
	_, refusals["edit"] = c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: rbcAccount.ID}})
	_, refusals["commit"] = c.CommitFile(v.SHA)
	_, refusals["retry"] = c.RetryFile(v.ID)
	for call, err := range refusals {
		if err == nil || err.Error() != "This file is still being read." {
			t.Errorf("%s of a reading entry = %v, want still being read", call, err)
		}
	}

	close(release)
	if got := (<-done)[0]; got.Status != "balanced" || got.ID != v.ID {
		t.Errorf("AddFiles = %+v, want %s balanced", got, v.ID)
	}
	if evs := rec.all(); len(evs) != 2 || evs[0].data.(FileView).Status != "reading" || evs[1].data.(FileView).Status != "balanced" {
		t.Errorf("events = %+v, want reading, then balanced", evs)
	}
}

// A file whose list is cleared while it is read doesn't come back when its
// read ends. Discard refuses a reading entry, so Start over clears it.
func TestReadEndsAfterListCleared(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	c, _ := newTestCore(t, gatePDF(started, release))
	addTestAccount(t, c, rbcAccount)
	done := make(chan []FileView)
	go func() { done <- c.AddFiles(writePDFs(t, 1)) }()
	waitStarted(t, started, 1)
	if _, err := c.StartOver(); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
	if got := c.PendingFiles(); len(got) != 0 {
		t.Errorf("list = %+v, want it empty", got)
	}
	if stored, err := c.led.PendingFiles(); err != nil || len(stored) != 0 {
		t.Errorf("stored = %+v, %v; want none", stored, err)
	}
}

func TestReadPanicBecomesError(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	c.reg.Add(statement.Parser{ID: "test-panic", Institution: "Test", Format: "Panic",
		Detect: func(f statement.File) statement.Confidence {
			if strings.HasSuffix(f.Name, ".boom") {
				panic("synthetic parser bug")
			}
			return statement.None
		},
	})
	c.Log.SetEnabled(true)
	views := c.AddFiles(append(writePDFs(t, 1, "bad.boom"), writePDFs(t, 1)...))
	if views[0].Status != "error" || views[0].ID == "" || strings.Contains(views[0].Message, "synthetic") {
		t.Errorf("panicking file = %+v, want an error entry without the panic text", views[0])
	}
	if views[1].Status != "balanced" {
		t.Errorf("other file = %s, want balanced", views[1].Status)
	}
	// The log names the panic's type and where it happened, never its text.
	logs, _ := filepath.Glob(filepath.Join(c.Log.Dir(), "*"))
	var text []byte
	for _, f := range logs {
		b, _ := os.ReadFile(f)
		text = append(text, b...)
	}
	for _, want := range []string{"read file panic: string at ", "TestReadPanicBecomesError", "files_test.go:"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("debug log lacks %q: %s", want, text)
		}
	}
	if strings.Contains(string(text), "synthetic") {
		t.Errorf("debug log holds the panic text: %s", text)
	}
}

func TestReadTimeoutBecomesError(t *testing.T) {
	defer func(d time.Duration) { extractTimeout = d }(extractTimeout)
	extractTimeout = 10 * time.Millisecond
	c, _ := newTestCore(t, gatePDF(make(chan struct{}, 10), nil)) // never released
	addTestAccount(t, c, rbcAccount)
	v := c.AddFiles(writePDFs(t, 1))[0]
	if v.Status != "error" || v.Message != "Reading this file took too long." {
		t.Errorf("view = %s %q, want the took-too-long error", v.Status, v.Message)
	}
	if _, err := c.RetryFile(v.ID); err != nil {
		t.Errorf("retry: %v", err)
	}
	if err := c.DiscardFile(v.ID); err != nil {
		t.Errorf("discard: %v", err)
	}
}

// TestFailedSaveRevertsAndSaysNotSaved breaks the stored list and checks each
// write that saves it: nothing changes and the error says so.
func TestFailedSaveRevertsAndSaysNotSaved(t *testing.T) {
	c, rec := newTestCore(t)
	addVisas(t, c, "visa-a", "visa-b")
	bad := writeBadPDF(t, "bad.pdf")
	views := c.AddFiles([]string{writePDFs(t, 1)[0], bad})
	if err := os.WriteFile(bad, []byte("%PDF-fake-9"), 0o644); err != nil {
		t.Fatal(err)
	}
	execSQL(t, c, "DROP TABLE pending_files")
	before := c.PendingFiles()
	writes := map[string]func() error{
		"edit": func() error {
			_, err := c.EditFile(views[0].SHA, []StatementEdit{{Index: 0, AccountID: "visa-a"}})
			return err
		},
		"retry":   func() error { _, err := c.RetryFile(views[1].ID); return err },
		"discard": func() error { return c.DiscardFile(views[1].ID) },
	}
	for name, write := range writes {
		if err := write(); err == nil || !strings.HasPrefix(err.Error(), "Not saved: ") {
			t.Errorf("%s = %v, want a Not saved error", name, err)
		}
		if after := c.PendingFiles(); !reflect.DeepEqual(after, before) {
			t.Errorf("after the failed %s: %+v; want %+v", name, after, before)
		}
	}

	c.AddFiles(writePDFs(t, 1))
	var told []string
	for _, e := range rec.all() {
		if e.name == "file:notsaved" {
			told = append(told, e.data.(string))
		}
	}
	if len(told) != 1 || !strings.HasPrefix(told[0], "Not saved: ") {
		t.Errorf("file:notsaved events = %q, want one Not saved message", told)
	}
}

func TestAddFilesSameContentTwice(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 1)[0]
	copyPath := filepath.Join(t.TempDir(), "renamed.pdf")
	copyBytes(t, p, copyPath)
	views := c.AddFiles([]string{p, copyPath})
	if views[0].Status != "balanced" || views[1].Status != "duplicate" {
		t.Fatalf("statuses %q, %q; want balanced, duplicate", views[0].Status, views[1].Status)
	}
	if !strings.Contains(views[1].Message, `"statement-1.pdf"`) {
		t.Errorf("duplicate Message %q doesn't name the original", views[1].Message)
	}
	if _, err := c.CommitFile(views[1].SHA); err == nil {
		t.Error("CommitFile on the duplicate: no error")
	}
	got := pendingBySHA(c, views[0].SHA)
	if len(got) != 1 || got[0].Status != "balanced" {
		t.Errorf("pending entries for the SHA = %+v, want one balanced", got)
	}

	// A renamed copy of a file already pending, in a later drop.
	if v := c.AddFiles([]string{copyPath})[0]; v.Status != "duplicate" {
		t.Errorf("later drop: status %q, want duplicate", v.Status)
	}
	if got := pendingBySHA(c, views[0].SHA); len(got) != 1 || got[0].Status != "balanced" {
		t.Errorf("after a later drop: %+v, want one balanced", got)
	}
}

func TestAddFilesRedropAfterRemoval(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 1)[0]
	sha := commitOne(t, c, p).SHA
	if err := c.led.RemoveAccount(rbcAccount.ID); err != nil {
		t.Fatal(err)
	}
	addTestAccount(t, c, rbcAccount)
	if v := c.AddFiles([]string{p})[0]; v.Status != "balanced" {
		t.Errorf("re-drop: status %q (%s), want balanced", v.Status, v.Message)
	}
	if got := pendingBySHA(c, sha); len(got) != 1 || got[0].Status != "balanced" {
		t.Errorf("pending entries for the SHA = %+v, want one balanced", got)
	}
}

func TestAddFilesLedgerDuplicate(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 1)[0]
	commitOne(t, c, p)
	v := c.AddFiles([]string{p})[0]
	if v.Status != "duplicate" || !strings.Contains(v.Message, "already in the ledger") {
		t.Errorf("view = %s %q, want duplicate, already in the ledger", v.Status, v.Message)
	}
}

func TestAddFilesUnreadable(t *testing.T) {
	c, _ := newTestCore(t)
	views := c.AddFiles([]string{t.TempDir(), filepath.Join(t.TempDir(), "missing.pdf")})
	for i, v := range views {
		if v.Status != "error" || v.SHA != "" || v.ID == "" || v.Message == "" {
			t.Errorf("views[%d] = %+v, want an error with no SHA and an ID", i, v)
		}
	}
	if got := c.PendingFiles(); len(got) != 2 {
		t.Errorf("PendingFiles = %+v, want both entries kept for a retry", got)
	}
}

func TestEditFileRefusesCommitted(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	v := commitOne(t, c, writePDFs(t, 1)[0])
	if _, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: rbcAccount.ID}}); err == nil {
		t.Error("EditFile on a committed file: no error")
	}
	if got := pendingBySHA(c, v.SHA); len(got) != 1 || got[0].Status != "committed" {
		t.Errorf("pending entries = %+v, want one committed", got)
	}
}

func TestAddFilesWithoutPDFReader(t *testing.T) {
	c, _ := newTestCore(t, func(cfg *Config) { cfg.PDF = nil })
	addTestAccount(t, c, rbcAccount)
	v := c.AddFiles(writePDFs(t, 1))[0]
	if v.Status != "unsupported" && v.Status != "error" {
		t.Errorf("status %q, want unsupported or error", v.Status)
	}
}

// addVisas adds RBC Visa accounts with no match text, so each is a candidate
// for the PDF fake's statement and none is picked for it.
func addVisas(t *testing.T, c *Core, ids ...string) {
	t.Helper()
	for _, id := range ids {
		a := rbcAccount
		a.ID, a.Wallet, a.Match = id, id, ""
		addTestAccount(t, c, a)
	}
}

func TestEditFileWrongAccountIsRefused(t *testing.T) {
	c, _ := newTestCore(t)
	addVisas(t, c, "visa-a", "visa-b")
	usd := rbcAccount
	usd.ID, usd.Wallet, usd.Currency = "visa-usd", "visa-usd", "USD"
	addTestAccount(t, c, usd)

	v := c.AddFiles(writePDFs(t, 1))[0]
	if v.Status != "needs-account" || len(v.Statements[0].Candidates) != 2 {
		t.Fatalf("view = %s, candidates %+v; want needs-account with 2", v.Status, v.Statements[0].Candidates)
	}
	if _, err := c.EditFile(v.SHA, []StatementEdit{{Index: 1, AccountID: "visa-a"}}); err == nil {
		t.Error("EditFile with an index out of range: no error")
	}
	if _, err := c.EditFile("nope", nil); err == nil {
		t.Error("EditFile with an unknown SHA: no error")
	}
	got, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: "visa-usd"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "refused" || got.Statements[0].Refused == "" {
		t.Errorf("view = %s, refused %q; want refused", got.Status, got.Statements[0].Refused)
	}
	if _, err := c.CommitFile(v.SHA); err == nil {
		t.Error("CommitFile of a refused file: no error")
	}
	if got, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: "visa-a"}}); err != nil || got.Status != "balanced" {
		t.Errorf("picking a candidate: %s, %v; want balanced", got.Status, err)
	}
}

func TestCommitFileRunsRules(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	if err := c.led.AddCategories("Food & Drink"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "MADE-UP GROCER", Category: "Food & Drink"}); err != nil {
		t.Fatal(err)
	}
	v := commitOne(t, c, writePDFs(t, 1)[0])
	if v.Status != "committed" || v.Categorized < 1 {
		t.Errorf("view = %s, categorized %d; want committed with rows categorized", v.Status, v.Categorized)
	}
	if _, err := c.CommitFile(v.SHA); err == nil {
		t.Error("committing again: no error")
	}
}

// TestCommitFileRollsBackWhenPairingFails: the file's rows go with the failed
// pairing, the file stays ready to commit, and a retry stores it.
func TestCommitFileRollsBackWhenPairingFails(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	v := c.AddFiles(writePDFs(t, 1))[0]
	state := func() any {
		txns, err := c.led.Txns(rbcAccount.ID)
		if err != nil {
			t.Fatal(err)
		}
		return []any{txns, c.PendingFiles()}
	}
	wantRolledBack(t, c, state, func() error { _, err := c.CommitFile(v.SHA); return err })
	if got, err := c.CommitFile(v.SHA); err != nil || got.Status != "committed" {
		t.Errorf("retry = %+v, %v; want committed", got, err)
	}
}

func TestCommitNeedsAccount(t *testing.T) {
	c, _ := newTestCore(t)
	v := c.AddFiles(writePDFs(t, 1))[0]
	if v.Status != "needs-account" {
		t.Fatalf("status %q, want needs-account", v.Status)
	}
	if _, err := c.CommitFile(v.SHA); err == nil {
		t.Error("CommitFile of a needs-account file: no error")
	}
}

func TestPendingFilesSeesAccountAddedLater(t *testing.T) {
	c, _ := newTestCore(t)
	v := c.AddFiles(writePDFs(t, 1))[0]
	if v.Status != "needs-account" || len(v.Statements[0].Candidates) != 0 {
		t.Fatalf("view = %s, candidates %+v; want needs-account with none", v.Status, v.Statements[0].Candidates)
	}
	addTestAccount(t, c, rbcAccount)
	got := pendingBySHA(c, v.SHA)
	if len(got) != 1 || len(got[0].Statements[0].Candidates) != 1 || got[0].Statements[0].Candidates[0] != (Choice{"rbc-visa", "RBC Visa"}) {
		t.Fatalf("PendingFiles = %+v, want rbc-visa as the candidate", got)
	}
	if got, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: "rbc-visa"}}); err != nil || got.Status != "balanced" {
		t.Errorf("picking the new account: %s, %v; want balanced", got.Status, err)
	}
}

func TestDiscardFile(t *testing.T) {
	c, _ := newTestCore(t)
	v := c.AddFiles(writePDFs(t, 1))[0]
	if err := c.DiscardFile(v.ID); err != nil {
		t.Fatal(err)
	}
	if got := c.PendingFiles(); got == nil || len(got) != 0 {
		t.Errorf("PendingFiles = %#v, want an empty slice", got)
	}
	if err := c.DiscardFile(v.ID); err == nil {
		t.Error("discarding twice: no error")
	}
}

// walletsJanView prepares the January Wise fixture, lets edit change the
// statement, and returns the files screen's view of it. The fixture's rows
// are +100.00, -12.34, -0.50 and -50.00, from 0.00 to 37.16.
func walletsJanView(t *testing.T, edit func(*statement.Statement)) StatementView {
	t.Helper()
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	data, err := os.ReadFile(walletsFixture(walletsJan))
	if err != nil {
		t.Fatal(err)
	}
	p := ingest.Prepare(c.reg, c.led, statement.NewFile(walletsJan, data, c.pdf(context.Background())))
	if len(p.Statements) != 1 {
		t.Fatalf("Prepare: %d statements, Err %q", len(p.Statements), p.Err)
	}
	edit(&p.Statements[0].St)
	accounts, err := c.led.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	v := c.fileView(p, accounts)
	if len(v.Statements) != 1 {
		t.Fatalf("view %+v, want one statement", v)
	}
	return v.Statements[0]
}

func TestFileViewArithmeticBalanced(t *testing.T) {
	st := walletsJanView(t, func(*statement.Statement) {})
	if st.In != "100.00" || st.Out != "-62.84" || st.InRows != 1 || st.OutRows != 3 {
		t.Errorf("In %q (%d rows), Out %q (%d rows); want 100.00 (1), -62.84 (3)", st.In, st.InRows, st.Out, st.OutRows)
	}
	if st.InRows+st.OutRows > st.Rows {
		t.Errorf("InRows %d + OutRows %d > Rows %d", st.InRows, st.OutRows, st.Rows)
	}
	if st.Closing != "37.16" || st.RowsSum != st.Closing || st.OffBy != "" {
		t.Errorf("Closing %q, RowsSum %q, OffBy %q; want 37.16, 37.16, \"\"", st.Closing, st.RowsSum, st.OffBy)
	}
}

func TestFileViewArithmeticWrongClosing(t *testing.T) {
	st := walletsJanView(t, func(s *statement.Statement) {
		wrong := money.Minor(99999)
		s.Closing = &wrong
	})
	if st.RowsSum != "37.16" || st.Closing != "999.99" || st.OffBy != "962.83" {
		t.Errorf("RowsSum %q, Closing %q, OffBy %q; want 37.16, 999.99, 962.83", st.RowsSum, st.Closing, st.OffBy)
	}
}

func TestFileViewArithmeticNoOpening(t *testing.T) {
	st := walletsJanView(t, func(s *statement.Statement) { s.Opening = nil })
	if st.RowsSum != "" || st.OffBy != "" || st.In != "100.00" {
		t.Errorf("RowsSum %q, OffBy %q, In %q; want \"\", \"\", 100.00", st.RowsSum, st.OffBy, st.In)
	}
}

func TestFileViewArithmeticNoRows(t *testing.T) {
	st := walletsJanView(t, func(s *statement.Statement) { s.Txns = nil })
	if st.In != "0.00" || st.Out != "0.00" || st.InRows != 0 || st.OutRows != 0 {
		t.Errorf("In %q (%d), Out %q (%d); want 0.00 (0), 0.00 (0)", st.In, st.InRows, st.Out, st.OutRows)
	}
}

// writeBadPDF writes a .pdf the PDF fake rejects, and returns its path.
func writeBadPDF(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("not a statement"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// failedStatus reports whether v is one of the two statuses a retry applies to.
func failedStatus(v FileView) bool { return v.Status == "error" || v.Status == "unsupported" }

func TestRetryFilePreparesAfterFix(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	good := writePDFs(t, 2)
	bad := writeBadPDF(t, "later.pdf")
	views := c.AddFiles([]string{good[0], bad, good[1]})
	if !failedStatus(views[1]) || views[1].ID == "" {
		t.Fatalf("bad file = %+v, want a stored error or unsupported entry with an ID", views[1])
	}
	if err := os.WriteFile(bad, []byte("%PDF-fake-9"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := c.RetryFile(views[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "balanced" || got.ID != views[1].ID || got.Name != "later.pdf" {
		t.Errorf("retried = %s %q id %q, want balanced later.pdf, same id", got.Status, got.Name, got.ID)
	}
	list := c.PendingFiles()
	if len(list) != 3 || list[1].ID != got.ID || list[1].SHA != got.SHA || list[0].ID != views[0].ID || list[2].ID != views[2].ID {
		t.Errorf("list = %+v, want the retried entry in place", list)
	}
	if rows, err := c.led.Txns(rbcAccount.ID); err != nil || len(rows) != 0 {
		t.Errorf("ledger rows = %d, %v; preparing must write nothing", len(rows), err)
	}
}

// A retried file that now holds the bytes of a listed one becomes a duplicate
// entry, and the listed one is untouched.
func TestRetryFileSameAsListed(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 1)[0]
	bad := writeBadPDF(t, "later.pdf")
	views := c.AddFiles([]string{p, bad})
	copyBytes(t, p, bad)
	got, err := c.RetryFile(views[1].ID)
	if err != nil || got.Status != "duplicate" || got.ID != views[1].ID || !strings.Contains(got.Message, `"statement-1.pdf"`) {
		t.Errorf("retried = %+v, %v; want a duplicate of statement-1.pdf", got, err)
	}
	if list := pendingBySHA(c, views[0].SHA); len(list) != 1 || list[0].Status != "balanced" {
		t.Errorf("listed file = %+v, want it balanced", list)
	}
}

// A retried file that is a stale committed entry's file again takes over
// from it, so it can be committed. A retry whose save fails changes nothing.
func TestRetryFileReplacesStaleCommitted(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 1)[0]
	bad := writeBadPDF(t, "later.pdf")
	failed := c.AddFiles([]string{bad})[0]
	sha := commitOne(t, c, p).SHA
	if err := c.led.RemoveAccount(rbcAccount.ID); err != nil { // the ledger forgets the file
		t.Fatal(err)
	}
	addTestAccount(t, c, rbcAccount)
	copyBytes(t, p, bad)
	before := c.PendingFiles()
	execSQL(t, c, "ALTER TABLE pending_files RENAME TO pending_off")
	if _, err := c.RetryFile(failed.ID); err == nil || !strings.HasPrefix(err.Error(), "Not saved: ") {
		t.Errorf("retry with the list unstorable = %v, want a Not saved error", err)
	}
	if after := c.PendingFiles(); !reflect.DeepEqual(after, before) {
		t.Errorf("after the failed retry: %+v; want %+v", after, before)
	}
	execSQL(t, c, "ALTER TABLE pending_off RENAME TO pending_files")
	if got, err := c.RetryFile(failed.ID); err != nil || got.Status != "balanced" || got.SHA != sha {
		t.Fatalf("retried = %+v, %v; want balanced", got, err)
	}
	if got := pendingBySHA(c, sha); len(got) != 1 || got[0].ID != failed.ID {
		t.Errorf("entries for the SHA = %+v, want only the retried one", got)
	}
	if _, err := c.CommitFile(sha); err != nil {
		t.Errorf("commit: %v", err)
	}
}

func TestRetryFileRefusesOtherStatuses(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 2)
	balanced := c.AddFiles([]string{p[0]})[0]
	committed := commitOne(t, c, p[1])
	dup := c.AddFiles([]string{p[1]})[0] // already in the ledger
	for _, v := range []FileView{balanced, committed, dup} {
		if v.ID == "" {
			t.Fatalf("%s entry has no ID", v.Status)
		}
		if _, err := c.RetryFile(v.ID); err == nil {
			t.Errorf("retry of a %s entry: no error", v.Status)
		}
	}
	if list := c.PendingFiles(); len(list) != 2 || list[0].Status != "balanced" || list[1].Status != "duplicate" {
		t.Errorf("list = %+v, want the entries untouched", list)
	}
}

func TestRetryFileRefusesEmptyAndUnknownID(t *testing.T) {
	c, _ := newTestCore(t)
	c.AddFiles([]string{writeBadPDF(t, "x.pdf")}) // an entry with no SHA must not match ""
	for _, id := range []string{"", "nope"} {
		if _, err := c.RetryFile(id); err == nil || !strings.Contains(err.Error(), "isn't in the list") {
			t.Errorf("RetryFile(%q) = %v, want isn't in the list", id, err)
		}
		if err := c.DiscardFile(id); err == nil {
			t.Errorf("DiscardFile(%q): no error", id)
		}
	}
	if n := len(c.PendingFiles()); n != 1 {
		t.Errorf("list has %d entries, want 1", n)
	}
}

// TestCloseDoesNotWaitForHungParser: Close returns while a parser that
// ignores the context is still running.
func TestCloseDoesNotWaitForHungParser(t *testing.T) {
	c, _ := newTestCore(t)
	started, hang := make(chan struct{}, 1), make(chan struct{})
	defer close(hang)
	c.reg.Add(statement.Parser{ID: "test-hang", Institution: "Test", Format: "Hang",
		Detect: func(f statement.File) statement.Confidence {
			if strings.HasSuffix(f.Name, ".hang") {
				started <- struct{}{}
				<-hang
			}
			return statement.None
		},
	})
	go c.AddFiles(writePDFs(t, 1, "a.hang"))
	waitStarted(t, started, 1)
	closed := make(chan error, 1)
	go func() { closed <- c.Close() }()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close waited for a parser that ignores its context")
	}
}

// TestCheckPanicBecomesError: a panic while a read file is checked against
// the ledger becomes an error entry.
func TestCheckPanicBecomesError(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	c, _ := newTestCore(t, gatePDF(started, release))
	addTestAccount(t, c, rbcAccount)
	done := make(chan FileView)
	go func() { done <- c.AddFiles(writePDFs(t, 1))[0] }()
	waitStarted(t, started, 1)
	c.mu.Lock()
	reg := c.reg
	c.reg = nil // the check panics on a nil registry
	c.mu.Unlock()
	close(release)
	v := <-done
	c.mu.Lock()
	c.reg = reg
	c.mu.Unlock()
	if v.Status != "error" || v.ID == "" {
		t.Errorf("view = %+v, want an error entry", v)
	}
}

// TestHideCommittedSetting: with the setting on, a committed file leaves the
// list, and turning it on drops files already committed. It survives a restart.
func TestHideCommittedSetting(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	pdfs := writePDFs(t, 2)
	if c.Boot().HideCommitted {
		t.Fatal("HideCommitted is on before it was set")
	}
	kept := commitOne(t, c, pdfs[0])
	if len(c.PendingFiles()) != 1 {
		t.Fatalf("setting off: list = %d files, want the committed one kept", len(c.PendingFiles()))
	}
	if err := c.SetHideCommitted(true); err != nil {
		t.Fatal(err)
	}
	if got := c.PendingFiles(); len(got) != 0 {
		t.Errorf("after turning it on, list = %+v; want %s dropped", got, kept.Name)
	}
	if v := commitOne(t, c, pdfs[1]); v.Status != "committed" {
		t.Errorf("commit with the setting on = %s, want committed", v.Status)
	}
	if got := c.PendingFiles(); len(got) != 0 {
		t.Errorf("setting on: list = %+v, want the committed file gone", got)
	}
	if !c.Boot().HideCommitted {
		t.Error("Boot().HideCommitted is off after SetHideCommitted(true)")
	}
	if v, _ := c.led.Setting(hideCommittedKey); v != "on" {
		t.Errorf("stored %q, want on", v)
	}
}

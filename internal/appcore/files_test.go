package appcore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// writePDFs writes n made-up PDF files with distinct bytes and returns their paths.
func writePDFs(t *testing.T, n int) []string {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for i := range n {
		p := filepath.Join(dir, fmt.Sprintf("statement-%d.pdf", i+1))
		if err := os.WriteFile(p, fmt.Appendf(nil, "%%PDF-fake-%d", i+1), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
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

// commitOne drops one file, commits it and returns its view.
func commitOne(t *testing.T, c *Core, path string) FileView {
	t.Helper()
	v := c.AddFiles([]string{path})[0]
	if v.Status != "balanced" {
		t.Fatalf("status %q (%s), want balanced", v.Status, v.Message)
	}
	got, err := c.CommitFile(v.SHA)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAddFilesBalanced(t *testing.T) {
	c, rec := newTestCore(t)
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
	if st.AccountID != "rbc-visa" || st.IDMethod != "content" || st.Account == "" || st.Rows == 0 || st.From == "" || st.Opening == "" {
		t.Errorf("statement = %+v, want rbc-visa matched by content", st)
	}
	if len(st.Candidates) != 1 || st.Candidates[0] != (Choice{"rbc-visa", "RBC Visa"}) {
		t.Errorf("Candidates = %+v", st.Candidates)
	}
	if evs := rec.all(); len(evs) != 1 || evs[0].name != "file:prepared" {
		t.Errorf("events = %+v, want one file:prepared", evs)
	}
	if got := pendingBySHA(c, v.SHA); len(got) != 1 {
		t.Errorf("PendingFiles has %d entries for the file, want 1", len(got))
	}
}

func TestAddFilesExtractsAtMostFour(t *testing.T) {
	var (
		mu           sync.Mutex
		active, peak int
		release      = make(chan struct{})
		started      = make(chan struct{}, 100)
	)
	c, _ := newTestCore(t, func(cfg *Config) {
		pdf := cfg.PDF
		cfg.PDF = func(data []byte, mode string) (string, error) {
			mu.Lock()
			active++
			peak = max(peak, active)
			mu.Unlock()
			started <- struct{}{}
			<-release
			mu.Lock()
			active--
			mu.Unlock()
			return pdf(data, mode)
		}
	})
	addTestAccount(t, c, rbcAccount)
	done := make(chan []FileView)
	go func() { done <- c.AddFiles(writePDFs(t, 8)) }()

	deadline := time.After(2 * time.Second)
	for range 4 {
		select {
		case <-started:
		case <-deadline:
			t.Fatal("fewer than 4 extractions started within 2 s")
		}
	}
	select {
	case <-started:
		t.Fatal("a 5th extraction started while 4 were running")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	views := <-done
	if peak != 4 {
		t.Errorf("peak = %d, want 4", peak)
	}
	if len(views) != 8 {
		t.Fatalf("got %d views, want 8", len(views))
	}
	for i, v := range views {
		if want := fmt.Sprintf("statement-%d.pdf", i+1); v.Name != want || v.Status != "balanced" {
			t.Errorf("views[%d] = %s %s, want %s balanced", i, v.Name, v.Status, want)
		}
	}
}

func TestAddFilesSameContentTwice(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 1)[0]
	copyPath := filepath.Join(t.TempDir(), "renamed.pdf")
	data, _ := os.ReadFile(p)
	if err := os.WriteFile(copyPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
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
	if err := c.led.SetCategories([]string{"Food & Drink"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "MADE-UP GROCER", Category: "Food & Drink"}); err != nil {
		t.Fatal(err)
	}
	v := commitOne(t, c, writePDFs(t, 1)[0])
	if v.Status != "committed" || v.Categorized < 1 || v.New == 0 {
		t.Errorf("view = %s, new %d, categorized %d; want committed with rows categorized", v.Status, v.New, v.Categorized)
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
	if got, err := c.CommitFile(v.SHA); err != nil || got.Status != "committed" || got.New == 0 {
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
	p := ingest.Prepare(c.reg, c.led, statement.NewFile(walletsJan, data, c.cfg.PDF))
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

func TestRetryFileMissingFile(t *testing.T) {
	c, _ := newTestCore(t)
	bad := writeBadPDF(t, "gone.pdf")
	v := c.AddFiles([]string{bad})[0]
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	got, err := c.RetryFile(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "error" || !strings.Contains(got.Message, "can't be read") || got.Name != "gone.pdf" || got.ID != v.ID {
		t.Errorf("retried = %+v, want a can't-be-read error on the same entry", got)
	}
	if list := c.PendingFiles(); len(list) != 1 || list[0].Message != got.Message {
		t.Errorf("list = %+v, want the entry kept with the new error", list)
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

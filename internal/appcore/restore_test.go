package appcore

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/statement"
)

// addPeriodless registers a parser that reads any ".nop" file as one CAD
// chequing statement with no period, and adds two accounts it could be.
func addPeriodless(t *testing.T, c *Core) {
	t.Helper()
	c.reg.Add(statement.Parser{ID: "test-nop", Institution: "Test", Format: "NOP",
		Kinds: []statement.Kind{statement.Chequing}, Proof: statement.ProofNone,
		Detect: func(f statement.File) statement.Confidence {
			if strings.HasSuffix(f.Name, ".nop") {
				return statement.Content
			}
			return statement.None
		},
		Parse: func(statement.File) ([]statement.Statement, error) {
			return []statement.Statement{{Account: "0000", Currency: "CAD", Kind: statement.Chequing, IDMethod: "content",
				Txns: []statement.Txn{{Date: time.Date(2024, 5, 2, 0, 0, 0, 0, time.UTC), Amount: 100, Description: "Sample"}}}}, nil
		},
	})
	for _, id := range []string{"nop-a", "nop-b"} {
		addTestAccount(t, c, ledger.Account{ID: id, Institution: "Test", Kind: statement.Chequing,
			Formats: []string{"test-nop"}, Currency: "CAD", Wallet: id})
	}
}

// ids returns the entry IDs of vs, in order.
func ids(vs []FileView) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.ID)
	}
	return out
}

func TestRestoreRoundTrip(t *testing.T) {
	c, _ := newTestCore(t)
	addPeriodless(t, c)
	p := writePDFs(t, 4, "a.nop", "b.nop", "c.nop", "d.nop")
	views := c.AddFiles(p[:3])
	edited, err := c.EditFile(views[1].SHA, []StatementEdit{{Index: 0, AccountID: "nop-a", From: "2024-05-01", To: "2024-05-31"}})
	if err != nil || edited.Status != "balanced" {
		t.Fatalf("EditFile = %s, %v; want balanced", edited.Status, err)
	}
	if _, err := c.EditFile(views[2].SHA, []StatementEdit{{Index: 0, AccountID: "nop-b"}}); err != nil {
		t.Fatal(err)
	}
	before := c.PendingFiles()

	c = restart(t, c)
	after := c.PendingFiles()
	if !slices.Equal(ids(after), ids(before)) || len(after) != 3 {
		t.Fatalf("restored IDs %v, want %v", ids(after), ids(before))
	}
	for i := range after {
		b, a := before[i], after[i]
		if a.Name != b.Name || a.SHA != b.SHA || a.Status != b.Status ||
			a.Statements[0].AccountID != b.Statements[0].AccountID || a.Statements[0].From != b.Statements[0].From || a.Statements[0].To != b.Statements[0].To {
			t.Errorf("entry %d = %+v, want %+v", i, a, b)
		}
	}
	if after[1].Status != "balanced" || after[2].Status != "needs-period" {
		t.Errorf("statuses %s, %s; want balanced, needs-period", after[1].Status, after[2].Status)
	}
	// A later drop gets an ID no restored entry has.
	if v := c.AddFiles(p[3:])[0]; v.ID == "" || slices.Contains(ids(after), v.ID) {
		t.Errorf("new entry ID %q is already taken", v.ID)
	}
}

func TestRestoreSkipsDiscardedAndCommitted(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	views := c.AddFiles(writePDFs(t, 3))
	if err := c.DiscardFile(views[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CommitFile(views[1].SHA); err != nil {
		t.Fatal(err)
	}
	c = restart(t, c)
	if got := c.PendingFiles(); len(got) != 1 || got[0].ID != views[2].ID {
		t.Errorf("restored %+v, want only %s", got, views[2].ID)
	}
}

func TestRestoreKeepsFileWhoseCommitRolledBack(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	v := c.AddFiles(writePDFs(t, 1))[0]
	wantRolledBack(t, c, func() any { return c.PendingFiles() }, func() error { _, err := c.CommitFile(v.SHA); return err })
	c = restart(t, c)
	if got := c.PendingFiles(); len(got) != 1 || got[0].ID != v.ID || got[0].Status != "balanced" {
		t.Errorf("restored %+v, want %s balanced", got, v.ID)
	}
}

func TestRestoreMovedFile(t *testing.T) {
	c, _ := newTestCore(t)
	addVisas(t, c, "visa-a", "visa-b")
	p := writePDFs(t, 3)
	views := c.AddFiles(p)
	if _, err := c.EditFile(views[1].SHA, []StatementEdit{{Index: 0, AccountID: "visa-a"}}); err != nil {
		t.Fatal(err)
	}
	moved := p[1] + ".moved"
	if err := os.Rename(p[1], moved); err != nil {
		t.Fatal(err)
	}
	c = restart(t, c)
	got := c.PendingFiles()
	if !slices.Equal(ids(got), ids(views)) {
		t.Fatalf("restored IDs %v, want %v", ids(got), ids(views))
	}
	// The message carries the system's cause, without the path the card already names.
	if m := got[1].Message; got[1].Status != "error" || !strings.HasPrefix(m, "This file can't be read: ") ||
		strings.Contains(m, p[1]) || got[1].Name != "statement-2.pdf" {
		t.Errorf("moved entry = %+v, want a can't-be-read error with its cause, named statement-2.pdf", got[1])
	}
	if got[0].Status != "needs-account" || got[2].Status != "needs-account" {
		t.Errorf("other entries = %s, %s; want both needs-account", got[0].Status, got[2].Status)
	}
	// Put back, a retry brings the edit back too.
	if err := os.Rename(moved, p[1]); err != nil {
		t.Fatal(err)
	}
	if v, err := c.RetryFile(got[1].ID); err != nil || v.Status != "balanced" || v.Statements[0].AccountID != "visa-a" {
		t.Errorf("retry = %+v, %v; want balanced on visa-a", v, err)
	}
}

func TestRestoreZipEntry(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	z := writeZip(t, "docs.zip", []zipEntry{pdfEntry("jan/a.pdf", 1), pdfEntry("b.pdf", 2)})
	views := c.AddFiles([]string{z})
	c = restart(t, c)
	got := c.PendingFiles()
	if !slices.Equal(ids(got), ids(views)) || viewNames(got) != "docs.zip › a.pdf|docs.zip › b.pdf" ||
		got[0].Status != "balanced" || got[1].Status != "balanced" {
		t.Errorf("restored %+v, want both zip entries balanced", got)
	}
}

func TestRestoreDropsEditForRemovedAccount(t *testing.T) {
	c, _ := newTestCore(t)
	addVisas(t, c, "visa-a", "visa-b", "visa-c")
	v := c.AddFiles(writePDFs(t, 1))[0]
	if got, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: "visa-a"}}); err != nil || got.Status != "balanced" {
		t.Fatalf("EditFile = %s, %v", got.Status, err)
	}
	if err := c.RemoveAccount("visa-a"); err != nil {
		t.Fatal(err)
	}
	c = restart(t, c)
	got := c.PendingFiles()
	if len(got) != 1 || got[0].ID != v.ID || got[0].Status != "needs-account" || got[0].Statements[0].AccountID != "" {
		t.Errorf("restored %+v, want %s needing an account", got, v.ID)
	}
}

// Boot lists the stored entries as reading and returns; the results follow.
func TestRestoreListsReadingFirst(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	views := c.AddFiles(writePDFs(t, 2))
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}, 2), make(chan struct{})
	cfg := c.cfg
	gatePDF(started, release)(&cfg)
	n, rec := bootTestCore(t, c.reg, cfg)
	waitStarted(t, started, 2)
	status := func() []string {
		var out []string
		for _, e := range rec.all() {
			v := e.data.(FileView)
			out = append(out, v.ID+" "+v.Status)
		}
		return out
	}
	reading := []string{views[0].ID + " reading", views[1].ID + " reading"}
	if got := status(); !slices.Equal(got, reading) {
		t.Fatalf("events while reading = %v, want %v", got, reading)
	}
	close(release)
	n.loading.Wait()
	if got := status(); len(got) != 4 || !slices.Equal(got[:2], reading) ||
		!slices.Contains(got[2:], views[0].ID+" balanced") || !slices.Contains(got[2:], views[1].ID+" balanced") {
		t.Errorf("events = %v, want both reading, then both balanced", got)
	}
}

// Two stored entries whose files now hold the same bytes: the one read second
// is a duplicate that keeps its ID and can be discarded.
func TestRestoreSameBytesTwice(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 2)
	c.AddFiles(p)
	copyBytes(t, p[0], p[1])
	c = restart(t, c)
	got := c.PendingFiles()
	dup := slices.IndexFunc(got, func(v FileView) bool { return v.Status == "duplicate" })
	if len(got) != 2 || dup < 0 || got[1-dup].Status != "balanced" || got[dup].ID == "" || got[dup].SHA != "" {
		t.Fatalf("restored %+v, want one balanced and one duplicate with an ID and no SHA", got)
	}
	if err := c.DiscardFile(got[dup].ID); err != nil {
		t.Errorf("discard the duplicate: %v", err)
	}
}

// TestDropBeforeBoot: a file dropped before Boot gets an error view without
// an ID, so it can't take a restored entry's ID.
func TestDropBeforeBoot(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writePDFs(t, 2)
	c.AddFiles(p[:1])
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	n := New(func(string, any) {}, c.Log, c.reg, c.cfg)
	t.Cleanup(func() { n.Close() })
	if v := n.AddFiles(p[1:])[0]; v.ID != "" || v.Status != "error" {
		t.Errorf("drop before Boot = %+v, want an error view without an ID", v)
	}
	n.Boot()
	n.loading.Wait()
	if got := n.PendingFiles(); len(got) != 1 || got[0].Status != "balanced" {
		t.Errorf("list = %+v, want the restored entry, balanced", got)
	}
}

// TestDropWhileRestoring: dropping a file while its stored entry is still
// being read gives a duplicate view without an ID, and the stored entry,
// with its edits, stays.
func TestDropWhileRestoring(t *testing.T) {
	c, _ := newTestCore(t)
	addVisas(t, c, "visa-a", "visa-b")
	p := writePDFs(t, 1)
	v := c.AddFiles(p)[0]
	if _, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: "visa-b"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}, 10), make(chan struct{})
	cfg := c.cfg
	gatePDF(started, release)(&cfg)
	n, rec := bootTestCore(t, c.reg, cfg)
	waitStarted(t, started, 1)
	done := make(chan FileView)
	go func() { done <- n.AddFiles(p)[0] }()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if len(rec.all()) >= 2 { // the restored entry, then the drop
			break
		}
	}
	close(release)
	dropped := <-done
	n.loading.Wait()
	if dropped.ID != "" || dropped.Status != "duplicate" {
		t.Errorf("drop = %+v, want a duplicate without an ID", dropped)
	}
	got := n.PendingFiles()
	if len(got) != 1 || got[0].ID != v.ID || got[0].Statements[0].AccountID != "visa-b" {
		t.Errorf("list = %+v, want the restored entry with its edit", got)
	}
}

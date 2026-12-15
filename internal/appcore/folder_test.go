package appcore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/pairing"
	"finex/internal/parsers"
	"finex/internal/statement"
)

// No test waits for the ticker: each calls lookFolder itself.
func init() { lookEvery = time.Hour }

const (
	overlapsStored  = "its dates overlap a statement already in this wallet"
	overlapsWaiting = "its dates overlap another file waiting in the list"
	passesAll       = "every check passed, so commit it when you're ready"
)

// folderCore returns a Core with rbcAccount whose statement folder is a new
// folder holding the files in present, by name.
func folderCore(t *testing.T, present map[string]string, opts ...func(*Config)) (*Core, *recorder, string) {
	t.Helper()
	c, rec := newTestCore(t, append(opts, shiftedPDF)...)
	addTestAccount(t, c, rbcAccount)
	dir := t.TempDir()
	for name, data := range present {
		writeFile(t, dir, name, data)
	}
	if v, err := c.SetStatementFolder(dir); err != nil || v.Path != dir || !v.Commit || v.Missing || v.Unrecognised == nil {
		t.Fatalf("SetStatementFolder = %+v, %v", v, err)
	}
	return c, rec, dir
}

// lookTwice looks at the folder twice, which picks up every file that is there.
func lookTwice(c *Core) {
	c.lookFolder()
	c.lookFolder()
}

// results returns the events so far without folder:reading.
func results(rec *recorder) []event {
	return slices.DeleteFunc(rec.all(), func(e event) bool { return e.name == "folder:reading" })
}

// looks returns the folder:looked events so far.
func looks(rec *recorder) []FolderLook {
	var out []FolderLook
	for _, e := range rec.all() {
		if e.name == "folder:looked" {
			out = append(out, e.data.(FolderLook))
		}
	}
	return out
}

// wantCounts checks the events' Committed and Waiting, as "committed/waiting".
func wantCounts(t *testing.T, rec *recorder, want ...string) {
	t.Helper()
	var got []string
	for _, l := range looks(rec) {
		got = append(got, fmt.Sprintf("%d/%d", l.Committed, l.Waiting))
	}
	if !slices.Equal(got, want) {
		t.Errorf("folder:looked events = %v, want %v", got, want)
	}
}

// wantWaits checks that the list holds exactly one uncommitted file, held back
// by reason, and that the wallet holds stored statements. It returns the file.
func wantWaits(t *testing.T, c *Core, reason string, stored int) FileView {
	t.Helper()
	var waiting []FileView
	for _, v := range c.PendingFiles() {
		if v.Status != "committed" {
			waiting = append(waiting, v)
		}
	}
	wantStored(t, c, stored)
	if len(waiting) != 1 || waiting[0].Waiting != reason || waiting[0].Auto {
		t.Fatalf("waiting = %+v, want one file with reason %q", waiting, reason)
	}
	return waiting[0]
}

func wantStored(t *testing.T, c *Core, n int) {
	t.Helper()
	if sts, err := c.led.Statements(rbcAccount.ID); err != nil || len(sts) != n {
		t.Errorf("wallet holds %d statements, %v; want %d", len(sts), err, n)
	}
}

// snapshot describes every file in dir: name, modified time and bytes.
func snapshot(t *testing.T, dir string) (out []string) {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		info, ierr := e.Info()
		if err != nil || ierr != nil {
			t.Fatal(err, ierr)
		}
		out = append(out, fmt.Sprint(e.Name(), info.ModTime(), data))
	}
	return out
}

func TestFolderCommitsCleanArrival(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	pdf := writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	z := writeFile(t, dir, "b.ZIP", string(zipBytes(t, []zipEntry{pdfEntry("in/b.pdf", 2), {name: "note.txt", data: []byte("hello")}})))
	before := snapshot(t, dir)
	c.lookFolder()
	if got := c.PendingFiles(); len(got) != 0 || len(results(rec)) != 0 {
		t.Fatalf("after one look: %+v, events %+v; want nothing", got, results(rec))
	}
	c.lookFolder()
	c.lookFolder()
	wantCounts(t, rec, "2/0")
	for data, want := range map[string]ledger.FileSource{
		"%PDF-fake-1": {Path: pdf, Auto: true}, "%PDF-fake-2": {Path: z, Entry: "in/b.pdf", Auto: true}} {
		if f, ok, err := c.led.FileBySHA(ledger.FileSHA([]byte(data))); !ok || err != nil || f.FileSource != want {
			t.Errorf("stored source = %+v, %v; want %+v", f.FileSource, err, want)
		}
	}
	list := c.PendingFiles()
	if len(list) != 2 || list[0].Status != "committed" || !list[0].Auto || !list[1].Auto {
		t.Errorf("list = %+v, want two files committed by finex", list)
	}
	if d, err := c.WalletDetail(rbcAccount.ID); err != nil || len(d.Statements) != 2 || !d.Statements[0].Auto {
		t.Errorf("WalletDetail = %+v, %v; want two statements added by finex", d.Statements, err)
	}
	if after := snapshot(t, dir); !slices.Equal(after, before) {
		t.Errorf("the folder's files changed:\n%v\n%v", before, after)
	}
}

// TestFolderCommitsRBCChequing: an RBC chequing PDF prints the balances that
// prove it, so it needs no click.
func TestFolderCommitsRBCChequing(t *testing.T) {
	chequing := func(cfg *Config) {
		cfg.PDF = func(_ context.Context, _ []byte, mode string) (string, error) {
			name := map[string]string{"-raw": "pages.txt", "-table": "pages.table.txt"}[mode]
			b, err := os.ReadFile(filepath.Join("..", "parsers", "rbcchequing", "testdata", name))
			return string(b), err
		}
	}
	c, rec, dir := folderCore(t, nil, chequing)
	addTestAccount(t, c, ledger.Account{ID: "rbc-chequing", Institution: "RBC", Kind: statement.Chequing,
		Formats: []string{"rbc-chequing-pdf"}, Currency: "CAD", Wallet: "RBC chequing", Match: "5551234"})
	writeFile(t, dir, "january.pdf", "%PDF-chequing")
	lookTwice(c)
	wantCounts(t, rec, "1/0")
	if rows, err := c.led.Txns("rbc-chequing"); err != nil || len(rows) != 8 {
		t.Errorf("wallet holds %d rows, %v; want 8", len(rows), err)
	}
}

// TestFolderCommitsQuietMonths: months without transactions commit by
// themselves, oldest first, though the folder lists the newest first.
func TestFolderCommitsQuietMonths(t *testing.T) {
	quiet := func(from, to string) string {
		return strings.Join([]string{"Your RBC personal savings", "From " + from + " to " + to, "Your account number: 12345-5551234",
			"Your opening balance on " + from + " $1,220.00", "Total deposits into your account + 0.00",
			"Total withdrawals from your account - 0.00", "Your closing balance on " + to + " = $1,220.00",
			"Details of your account activity", "Date Description Withdrawals ($) Deposits ($) Balance ($)",
			"- No activity for this period - - -"}, "\n")
	}
	savings := func(cfg *Config) {
		cfg.PDF = func(_ context.Context, data []byte, mode string) (string, error) {
			switch string(data) {
			case "%PDF-feb":
				return quiet("January 12, 2024", "February 12, 2024"), nil
			case "%PDF-mar":
				return quiet("February 12, 2024", "March 12, 2024"), nil
			}
			name := map[string]string{"-raw": "pages.txt", "-table": "pages.table.txt"}[mode]
			b, err := os.ReadFile(filepath.Join("..", "parsers", "rbcchequing", "testdata", name))
			return strings.ReplaceAll(string(b), "RBC personal banking", "RBC personal savings"), err
		}
	}
	c, rec, dir := folderCore(t, nil, savings)
	addTestAccount(t, c, ledger.Account{ID: "rbc-savings", Institution: "RBC", Kind: statement.Savings,
		Formats: []string{"rbc-chequing-pdf"}, Currency: "CAD", Wallet: "RBC savings", Match: "5551234"})
	writeFile(t, dir, "1-march.pdf", "%PDF-mar")
	writeFile(t, dir, "2-february.pdf", "%PDF-feb")
	writeFile(t, dir, "3-january.pdf", "%PDF-jan")
	lookTwice(c)
	wantCounts(t, rec, "3/0")
}

// TestFolderHideCommitted: with committed files hidden, no event brings the
// card back.
func TestFolderHideCommitted(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	if err := c.SetHideCommitted(true); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	lookTwice(c)
	wantCounts(t, rec, "1/0")
	if got := c.PendingFiles(); len(got) != 0 || len(results(rec)) != 1 {
		t.Errorf("list %+v, events %+v; want no card and one event", got, results(rec))
	}
}

func TestFolderSwitchOff(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	if err := c.SetFolderCommit(false); err != nil {
		t.Fatal(err)
	}
	if v, err := c.StatementFolder(); err != nil || v.Commit {
		t.Fatalf("StatementFolder = %+v, %v; want Commit off", v, err)
	}
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	lookTwice(c)
	wantCounts(t, rec, "0/1")
	wantWaits(t, c, passesAll, 0)

	// Waiting files stay the user's, whatever the switch says later.
	if err := c.SetFolderCommit(true); err != nil {
		t.Fatal(err)
	}
	lookTwice(c)
	wantWaits(t, c, passesAll, 0)
}

// TestFolderPresentFilesWait also renames the file in letter case only, which
// Windows treats as the same name.
func TestFolderPresentFilesWait(t *testing.T) {
	c, rec, dir := folderCore(t, map[string]string{"Été.pdf": "%PDF-fake-1"})
	if err := os.Rename(filepath.Join(dir, "Été.pdf"), filepath.Join(dir, "éTÉ.PDF")); err != nil {
		t.Fatal(err)
	}
	lookTwice(c)
	wantCounts(t, rec, "0/1")
	if v := wantWaits(t, c, passesAll, 0); v.Name != "éTÉ.PDF" || v.Status != "balanced" {
		t.Errorf("card = %+v, want éTÉ.PDF balanced", v)
	}
}

func TestFolderPresentFilesWaitAfterRestart(t *testing.T) {
	c, _, _ := folderCore(t, map[string]string{"a.pdf": "%PDF-fake-1"})
	c = restart(t, c)
	lookTwice(c)
	wantWaits(t, c, passesAll, 0)
}

// TestFolderPresentUnknown: while finex can't tell which files were there,
// it takes none, and a later look still knows them.
func TestFolderPresentUnknown(t *testing.T) {
	c, rec, _ := folderCore(t, map[string]string{"a.pdf": "%PDF-fake-1"})
	execSQL(t, c, "ALTER TABLE folder_present RENAME TO away")
	lookTwice(c)
	if got := c.PendingFiles(); len(got) != 0 {
		t.Errorf("list = %+v, want nothing taken", got)
	}
	wantStored(t, c, 0)
	execSQL(t, c, "ALTER TABLE away RENAME TO folder_present")
	lookTwice(c)
	wantCounts(t, rec, "0/1")
	wantWaits(t, c, passesAll, 0)
}

// TestFolderHoldsShiftedCopy is the original bug: the same rows in another
// file, with the period a day longer.
func TestFolderHoldsShiftedCopy(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	lookTwice(c)
	writeFile(t, dir, "a (1).pdf", "%PDF-shifted")
	lookTwice(c)
	wantCounts(t, rec, "1/0", "0/1")
	if v := wantWaits(t, c, overlapsStored, 1); v.Statements[0].Known != 4 {
		t.Errorf("Known = %d, want 4", v.Statements[0].Known)
	}
}

func TestFolderHoldsBothCopies(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	writeFile(t, dir, "b.pdf", "%PDF-shifted")
	lookTwice(c)
	wantCounts(t, rec, "0/2")
	wantStored(t, c, 0)
	for _, v := range c.PendingFiles() {
		if v.Waiting != overlapsWaiting {
			t.Errorf("%s: Waiting = %q, want %q", v.Name, v.Waiting, overlapsWaiting)
		}
	}
}

// TestFolderTakesAFileOnce: a removed or discarded file doesn't come back,
// and one finex already has gets no card, under any name.
func TestFolderTakesAFileOnce(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	byHand := c.AddFiles(writePDFs(t, 4)[2:])
	if _, err := c.CommitFile(byHand[0].SHA); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "committed by hand.pdf", "%PDF-fake-3")
	writeFile(t, dir, "waiting by hand.pdf", "%PDF-fake-4")
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	writeFile(t, dir, "same as a.pdf", "%PDF-fake-1")
	lookTwice(c)
	wantCounts(t, rec, "1/0")
	if err := c.SetFolderCommit(false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "b.pdf", "%PDF-fake-2")
	lookTwice(c)
	wantCounts(t, rec, "1/0", "0/1")

	for _, v := range c.PendingFiles() {
		if v.Status == "committed" {
			if _, err := c.RemoveFile(v.SHA); err != nil {
				t.Fatal(err)
			}
		} else if err := c.DiscardFile(v.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.SetFolderCommit(true); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "a (1).pdf", "%PDF-fake-1")
	writeFile(t, dir, "b (1).pdf", "%PDF-fake-2")
	writeFile(t, dir, "zipped.zip", string(zipBytes(t, []zipEntry{pdfEntry("a.pdf", 1)})))
	lookTwice(c)
	wantCounts(t, rec, "1/0", "0/1")
	c = restart(t, c)
	lookTwice(c)
	if got := c.PendingFiles(); len(got) != 0 {
		t.Errorf("after a restart: %+v, want an empty list", got)
	}
	wantStored(t, c, 0)
}

func TestFolderGrowingFile(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	writeFile(t, dir, "a.csv", "hel")
	c.lookFolder()
	writeFile(t, dir, "a.csv", "hello")
	c.lookFolder()
	if n := len(looks(rec)); n != 0 {
		t.Errorf("%d events while the file grew, want none", n)
	}
	c.lookFolder()
	if n := len(looks(rec)); n != 1 {
		t.Errorf("%d events once the file stayed the same, want 1", n)
	}
}

// addNote registers a parser that reads note.csv as a clean statement of a
// wallet of its own, which Hold lets through.
func addNote(t *testing.T, c *Core) {
	t.Helper()
	day := time.Date(2024, 5, 2, 0, 0, 0, 0, time.UTC)
	opening, closing := money.Minor(0), money.Minor(100)
	c.reg.Add(statement.Parser{ID: "test-note", Institution: "Test", Format: "Note",
		Kinds: []statement.Kind{statement.Chequing}, Proof: statement.ProofStatement,
		Detect: func(f statement.File) statement.Confidence {
			if f.Name == "note.csv" {
				return statement.Content
			}
			return statement.None
		},
		Parse: func(statement.File) ([]statement.Statement, error) {
			return []statement.Statement{{Account: "0007", Currency: "CAD", Kind: statement.Chequing, IDMethod: "content",
				From: day, To: day, Opening: &opening, Closing: &closing,
				Txns: []statement.Txn{{Date: day, Amount: 100, Description: "Sample", SourceID: "n1"}}}}, nil
		},
	})
	addTestAccount(t, c, ledger.Account{ID: "note", Institution: "Test", Kind: statement.Chequing,
		Formats: []string{"test-note"}, Currency: "CAD", Wallet: "Note", Match: "0007"})
}

func TestFolderUnrecognised(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	writeFile(t, dir, "note.csv", "hello")
	broken := writeFile(t, dir, "broken.zip", "hello zip")
	writeFile(t, dir, "ignored.txt", "hello text")
	if err := os.Mkdir(filepath.Join(dir, "folder.pdf"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookTwice(c)
	c.lookFolder()
	if got := c.PendingFiles(); len(got) != 0 {
		t.Errorf("list = %+v, want no card", got)
	}
	names := []string{"broken.zip", "note.csv"}
	if got := looks(rec); len(got) != 1 || !slices.Equal(got[0].Folder.Unrecognised, names) || got[0].Waiting != 0 {
		t.Errorf("events = %+v, want one naming %v", got, names)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	c.lookFolder()
	if v, err := c.StatementFolder(); err != nil || !slices.Equal(v.Unrecognised, names[1:]) || len(looks(rec)) != 2 {
		t.Errorf("StatementFolder = %+v, %v; want only note.csv and one more event", v, err)
	}

	// A version that reads it lists it, and it waits although it is clean.
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c, rec = bootTestCore(t, parsers.Registry(), c.cfg)
	addNote(t, c)
	lookTwice(c)
	wantCounts(t, rec, "0/1")
	wantWaits(t, c, passesAll, 0)

	// The same file arriving after that version does commit.
	other, rec, dir := folderCore(t, nil)
	addNote(t, other)
	writeFile(t, dir, "note.csv", "hello")
	lookTwice(other)
	wantCounts(t, rec, "1/0")
}

// TestFolderErrorCard: a file of a known format that can't be read gets a card.
func TestFolderErrorCard(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	c.reg.Add(statement.Parser{ID: "test-bad", Institution: "Test", Format: "Bad",
		Detect: func(f statement.File) statement.Confidence {
			if f.Name == "bad.csv" {
				return statement.Content
			}
			return statement.None
		},
		Parse: func(statement.File) ([]statement.Statement, error) { return nil, errors.New("line 2 has no date") },
	})
	writeFile(t, dir, "bad.csv", "hello")
	lookTwice(c)
	c.lookFolder()
	wantCounts(t, rec, "0/1")
	if got := c.PendingFiles(); len(got) != 1 || got[0].Status != "error" || got[0].Message == "" {
		t.Errorf("list = %+v, want one error card", got)
	}
}

func TestFolderMissing(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	lookTwice(c)
	if got := looks(rec); len(got) != 1 || !got[0].Folder.Missing {
		t.Errorf("events = %+v, want one with Missing", got)
	}
	if v, err := c.StatementFolder(); err != nil || !v.Missing || v.Path != dir {
		t.Errorf("StatementFolder = %+v, %v; want it missing", v, err)
	}
	if err := os.Rename(dir+"-away", dir); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	lookTwice(c)
	wantCounts(t, rec, "0/0", "0/0", "1/0")
	if got := looks(rec); got[len(got)-1].Folder.Missing {
		t.Error("the folder is back but still reported missing")
	}
}

func TestFolderCommitFails(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	auto, failed := c.auto, false
	c.auto = func(l *ledger.Ledger, now time.Time) (pairing.Result, error) {
		if !failed {
			failed = true
			return failingAuto(l, now)
		}
		return auto(l, now)
	}
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	writeFile(t, dir, "b.pdf", "%PDF-fake-2")
	lookTwice(c)
	lookTwice(c)
	wantCounts(t, rec, "1/1")
	v := wantWaits(t, c, "", 1)
	if v.Name != "a.pdf" || v.Status != "balanced" || !strings.HasPrefix(v.Message, "Not saved: pairing couldn't finish: boom") {
		t.Errorf("card = %+v, want a.pdf with the error", v)
	}
	if got, err := c.CommitFile(v.SHA); err != nil || got.Message != "" || got.Auto {
		t.Errorf("CommitFile = %+v, %v; want it committed by the user", got, err)
	}
}

// TestFolderSaveFails: a list that can't be stored takes no file, so none is
// remembered without being stored, and says so once.
func TestFolderSaveFails(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	execSQL(t, c, "CREATE TRIGGER broken BEFORE INSERT ON pending_files BEGIN SELECT RAISE(ABORT, 'boom'); END")
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	lookTwice(c)
	c.lookFolder()
	evs := results(rec)
	if len(evs) != 1 || evs[0].name != "file:notsaved" || !strings.HasPrefix(evs[0].data.(string), "Not saved: ") {
		t.Errorf("events = %+v, want one file:notsaved", evs)
	}
	if got := c.PendingFiles(); len(got) != 0 {
		t.Errorf("list = %+v, want it empty", got)
	}
	if m, err := c.led.FolderFiles(); err != nil || len(m) != 0 {
		t.Errorf("remembered = %v, %v; want nothing", m, err)
	}
	execSQL(t, c, "DROP TRIGGER broken")
	c.lookFolder()
	wantCounts(t, rec, "1/0")
}

// TestFolderLookDropped ends a look whose files are read but not listed yet
// in each way, and checks that nothing is listed, stored or remembered.
func TestFolderLookDropped(t *testing.T) {
	for name, interrupt := range map[string]func(*testing.T, *Core, string){
		"start over": func(t *testing.T, c *Core, _ string) {
			if _, err := c.StartOver(); err != nil {
				t.Fatal(err)
			}
			if v, err := c.StatementFolder(); err != nil || v.Path != "" {
				t.Errorf("StatementFolder after Start over = %+v, %v; want it off", v, err)
			}
		},
		"same folder chosen again": func(t *testing.T, c *Core, dir string) {
			if _, err := c.SetStatementFolder(dir); err != nil {
				t.Fatal(err)
			}
		},
		"folder stopped": func(t *testing.T, c *Core, _ string) {
			if v, err := c.SetStatementFolder(""); err != nil || v.Path != "" {
				t.Fatalf("SetStatementFolder(\"\") = %+v, %v", v, err)
			}
		},
		"a file is being read": func(t *testing.T, c *Core, _ string) {
			c.mu.Lock()
			c.files = append(c.files, &fileEntry{view: readingView("f99", "x.pdf")})
			c.mu.Unlock()
			t.Cleanup(func() { c.files = nil })
		},
		"close": func(t *testing.T, c *Core, _ string) {
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			started, release := make(chan struct{}, 10), make(chan struct{})
			c, rec, dir := folderCore(t, nil, gatePDF(started, release))
			writeFile(t, dir, "a.pdf", "%PDF-fake-1")
			c.lookFolder()
			done := make(chan struct{})
			go func() { c.lookFolder(); close(done) }()
			waitStarted(t, started, 1)
			interrupt(t, c, dir)
			close(release)
			<-done
			if evs := results(rec); len(evs) != 0 {
				t.Errorf("events = %+v, want none", evs)
			}
			led := c.led
			if led == nil {
				var err error
				if led, err = ledger.Open(filepath.Join(c.cfg.DataDir, "finex.db")); err != nil {
					t.Fatal(err)
				}
				defer led.Close()
			}
			pending, err1 := led.PendingFiles()
			seen, err2 := led.FolderFiles()
			_, stored, err3 := led.FileBySHA(ledger.FileSHA([]byte("%PDF-fake-1")))
			if len(pending) != 0 || len(seen) != 0 || stored || err1 != nil || err2 != nil || err3 != nil {
				t.Errorf("stored list %+v, remembered %v, committed %v (%v, %v, %v); want nothing", pending, seen, stored, err1, err2, err3)
			}
		})
	}
}

func TestFolderWaitingReason(t *testing.T) {
	c, rec := newTestCore(t)
	dir := t.TempDir()
	if _, err := c.SetStatementFolder(dir); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	lookTwice(c)
	wantCounts(t, rec, "0/1")
	const reason = "finex can't tell which wallet it belongs to"
	if evs := results(rec); evs[0].name != "file:prepared" || evs[0].data.(FileView).Waiting != reason {
		t.Errorf("first event = %+v, want the card with its reason", evs[0])
	}
	c = restart(t, c)
	wantWaits(t, c, reason, 0)
	addTestAccount(t, c, rbcAccount)
	wantWaits(t, c, passesAll, 0)
	lookTwice(c)
	v := wantWaits(t, c, passesAll, 0)
	if got := c.AddFiles(writePDFs(t, 2)[1:])[0]; got.Waiting != "" {
		t.Errorf("a dropped file has Waiting %q, want none", got.Waiting)
	}
	if _, err := c.CommitFile(v.SHA); err != nil {
		t.Errorf("committing it by hand: %v", err)
	}
}

func TestSetStatementFolderRefuses(t *testing.T) {
	c, _, dir := folderCore(t, nil)
	before, err := c.StatementFolder()
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{writeFile(t, dir, "a.pdf", "x"), filepath.Join(dir, "missing"), " "} {
		if _, err := c.SetStatementFolder(bad); err == nil || !strings.HasPrefix(err.Error(), "This folder can't be read: ") {
			t.Errorf("SetStatementFolder(%q) = %v, want it refused", bad, err)
		}
	}
	if after, err := c.StatementFolder(); err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("StatementFolder = %+v, %v; want %+v", after, err, before)
	}
}

// watchedCore boots a Core whose watcher ticks every millisecond. Each
// folder:looked event goes to the returned channel.
func watchedCore(t *testing.T, cfg Config) (*Core, <-chan FolderLook) {
	t.Helper()
	defer func(d time.Duration) { lookEvery = d }(lookEvery)
	lookEvery = time.Millisecond
	looked := make(chan FolderLook, 100)
	c := newCore(func(name string, data any) {
		if name == "folder:looked" {
			looked <- data.(FolderLook)
		}
	}, parsers.Registry(), cfg)
	t.Cleanup(func() { c.Close() })
	if s := c.Boot(); s.Error != "" {
		t.Fatal(s.Error)
	}
	return c, looked
}

func TestWatcherLooksUntilClose(t *testing.T) {
	c, looked := watchedCore(t, testConfig(t))
	addTestAccount(t, c, rbcAccount)
	dir := t.TempDir()
	if _, err := c.SetStatementFolder(dir); err != nil {
		t.Fatal(err)
	}
	for i, p := range writePDFs(t, 2) { // the second needs ticks after the first
		if err := os.Rename(p, filepath.Join(dir, filepath.Base(p))); err != nil {
			t.Fatal(err)
		}
		select {
		case l := <-looked:
			if l.Committed != 1 {
				t.Errorf("file %d: look = %+v, want it committed", i+1, l)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("file %d wasn't picked up within 10 s", i+1)
		}
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.watching:
	case <-time.After(10 * time.Second):
		t.Error("the watcher still runs 10 s after Close")
	}
}

// TestWatcherNeedsStoredList: when the stored list can't be read nothing
// watches the folder, since saving an arrival would overwrite the list, and
// the page is told once, at its first PendingFiles, if a folder is chosen.
func TestWatcherNeedsStoredList(t *testing.T) {
	for _, chosen := range []bool{true, false} {
		c, _, _ := folderCore(t, nil)
		if !chosen {
			if _, err := c.SetStatementFolder(""); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		execSQL(t, c, "ALTER TABLE pending_files RENAME TO away")
		c, rec := bootTestCore(t, parsers.Registry(), c.cfg)
		if c.watching != nil {
			t.Errorf("chosen %v: the folder is watched", chosen)
		}
		if got := rec.all(); len(got) != 0 {
			t.Errorf("chosen %v: Boot sent %+v, before the page listens", chosen, got)
		}
		c.PendingFiles()
		c.PendingFiles()
		var want []event
		if chosen {
			want = []event{{"file:notsaved", "The statement folder isn't being watched, because the files list couldn't be read. Restart finex to try again."}}
		}
		if got := rec.all(); !reflect.DeepEqual(got, want) {
			t.Errorf("chosen %v: events = %+v, want %+v", chosen, got, want)
		}
	}
}

// TestStartOverStartsWatcher: the list that couldn't be read is gone, so the
// looks start and the page gets no warning.
func TestStartOverStartsWatcher(t *testing.T) {
	c, _, dir := folderCore(t, nil)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	execSQL(t, c, "ALTER TABLE pending_files RENAME TO away")
	c, rec := bootTestCore(t, parsers.Registry(), c.cfg)
	if _, err := c.StartOver(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetStatementFolder(dir); err != nil {
		t.Fatal(err)
	}
	c.PendingFiles()
	if got := rec.all(); len(got) != 0 {
		t.Errorf("events = %+v, want no warning", got)
	}
	if c.watching == nil {
		t.Fatal("the folder isn't watched after Start over")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.watching:
	case <-time.After(10 * time.Second):
		t.Error("the watcher still runs 10 s after Close")
	}
}

// TestFolderCopyOfPresentFileWaits: the copy's name is new and sorts first.
func TestFolderCopyOfPresentFileWaits(t *testing.T) {
	pdf := "%PDF-fake-1"
	zipped := string(zipBytes(t, []zipEntry{pdfEntry("in/x.pdf", 1)}))
	for name, tc := range map[string]struct{ present, data, copy string }{
		"plain file":     {"b.pdf", pdf, pdf},
		"entry of a zip": {"b.zip", zipped, pdf},
		"zipped later":   {"b.pdf", pdf, zipped},
		"the same zip":   {"b.zip", zipped, zipped},
	} {
		t.Run(name, func(t *testing.T) {
			c, rec, dir := folderCore(t, map[string]string{tc.present: tc.data})
			ext := ".pdf"
			if tc.copy == zipped {
				ext = ".zip"
			}
			writeFile(t, dir, "a"+ext, tc.copy)
			lookTwice(c)
			wantCounts(t, rec, "0/1")
			wantWaits(t, c, passesAll, 0)
		})
	}
}

// TestFolderPresentZipWaits: the zip's name decides for its entries.
func TestFolderPresentZipWaits(t *testing.T) {
	c, _, _ := folderCore(t, map[string]string{"b.zip": string(zipBytes(t, []zipEntry{pdfEntry("x.pdf", 1)}))})
	lookTwice(c)
	wantWaits(t, c, passesAll, 0)
}

// TestFolderZipEntryUnrecognisedBefore: content finex didn't recognise as a
// plain file waits when it arrives in a zip.
func TestFolderZipEntryUnrecognisedBefore(t *testing.T) {
	c, _, dir := folderCore(t, nil)
	plain := writeFile(t, dir, "note.csv", "hello")
	lookTwice(c)
	if err := os.Remove(plain); err != nil {
		t.Fatal(err)
	}
	addNote(t, c)
	writeFile(t, dir, "note.zip", string(zipBytes(t, []zipEntry{{name: "note.csv", data: []byte("hello")}})))
	lookTwice(c)
	wantWaits(t, c, passesAll, 0)
	if sts, err := c.led.Statements("note"); err != nil || len(sts) != 0 {
		t.Errorf("the note wallet holds %d statements, %v; want none", len(sts), err)
	}
}

// TestFolderZipProblemsShow: a zip entry that can't be unpacked gets a card,
// and a zip over the limit is named, so neither goes missing.
func TestFolderZipProblemsShow(t *testing.T) {
	defer func(n int64) { maxZipBytes = n }(maxZipBytes)
	maxZipBytes = 2000
	c, rec, dir := folderCore(t, nil)
	z := string(zipBytes(t, []zipEntry{pdfEntry("good.pdf", 1), pdfEntry("torn.pdf", 2)}))
	writeFile(t, dir, "a.zip", strings.Replace(z, "%PDF-fake-2", "%PDF-fake-3", 1)) // breaks the checksum
	writeFile(t, dir, "big.zip", strings.Repeat("x", 3000))
	lookTwice(c)
	wantCounts(t, rec, "1/1")
	if v := wantWaits(t, c, "", 1); v.Name != "a.zip › torn.pdf" || v.Status != "error" || v.Message == "" {
		t.Errorf("card = %+v, want an error card for torn.pdf", v)
	}
	if v, err := c.StatementFolder(); err != nil || !slices.Equal(v.Unrecognised, []string{"big.zip"}) {
		t.Errorf("StatementFolder = %+v, %v; want big.zip unrecognised", v, err)
	}
}

// TestFolderZipUnsupportedEntryShows: a statement of an unknown bank beside a
// recognised one gets a "Not supported" card. Once finex reads that bank, Retry
// reads it, and it still waits. Other unknown files in the zip stay out.
func TestFolderZipUnsupportedEntryShows(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	writeFile(t, dir, "a.zip", string(zipBytes(t, []zipEntry{
		pdfEntry("good.pdf", 1), {name: "note.csv", data: []byte("hello")}, {name: "note.txt", data: []byte("hello text")}})))
	lookTwice(c)
	wantCounts(t, rec, "1/1")
	if v := wantWaits(t, c, "", 1); v.Name != "a.zip › note.csv" || v.Status != "unsupported" {
		t.Fatalf("card = %+v, want note.csv unsupported", v)
	}

	addNote(t, c)
	if _, err := c.RetryFile(c.PendingFiles()[1].ID); err != nil {
		t.Fatal(err)
	}
	lookTwice(c)
	if v := wantWaits(t, c, passesAll, 1); v.Status != "balanced" {
		t.Errorf("card = %+v, want it balanced", v)
	}
}

// TestFolderFileChangedBeforeRead: a file that isn't what the look saw, by
// size or by modified time, counts as unread.
func TestFolderFileChangedBeforeRead(t *testing.T) {
	c, _, dir := folderCore(t, nil)
	info, err := os.Stat(writeFile(t, dir, "a.pdf", "%PDF-fake-1"))
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		saw    folderFile
		unread bool
	}{
		"as seen":        {folderFile{size: info.Size(), mod: info.ModTime()}, false},
		"longer now":     {folderFile{size: info.Size() - 1, mod: info.ModTime()}, true},
		"modified since": {folderFile{size: info.Size(), mod: info.ModTime().Add(-time.Second)}, true},
	} {
		got := c.readFolder(dir, []string{"a.pdf"}, nil, &folderState{seen: map[string]folderFile{"a.pdf": tc.saw}})
		if got[0].unread != tc.unread || (got[0].sha == "") != tc.unread {
			t.Errorf("%s: unread %v, SHA %q; want unread %v", name, got[0].unread, got[0].sha, tc.unread)
		}
	}
}

// TestFolderSwitchedOffWhileReading: the switch counts as it is when the file
// is read, not when the look began.
func TestFolderSwitchedOffWhileReading(t *testing.T) {
	started, release := make(chan struct{}, 10), make(chan struct{})
	c, _, dir := folderCore(t, nil, gatePDF(started, release))
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	c.lookFolder()
	done := make(chan struct{})
	go func() { c.lookFolder(); close(done) }()
	waitStarted(t, started, 1)
	if err := c.SetFolderCommit(false); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
	wantWaits(t, c, passesAll, 0)
}

// TestFolderKeepsParsedFiles: a look that can't land, because a listed file is
// being read or the list can't be saved, keeps what it parsed for the next one.
func TestFolderKeepsParsedFiles(t *testing.T) {
	started, release := make(chan struct{}, 100), make(chan struct{})
	c, rec, dir := folderCore(t, nil, gatePDF(started, release))
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	c.lookFolder()
	done := make(chan struct{})
	go func() { c.lookFolder(); close(done) }()
	waitStarted(t, started, 1)
	c.mu.Lock()
	c.files = []*fileEntry{{view: readingView("f99", "x.pdf")}}
	c.mu.Unlock()
	close(release)
	<-done
	for len(started) > 0 {
		<-started
	}
	c.mu.Lock()
	c.files = nil
	c.mu.Unlock()

	execSQL(t, c, "CREATE TRIGGER broken BEFORE INSERT ON pending_files BEGIN SELECT RAISE(ABORT, 'boom'); END")
	c.lookFolder()
	execSQL(t, c, "DROP TRIGGER broken")
	c.lookFolder()
	wantCounts(t, rec, "1/0")
	if n := len(started); n != 0 {
		t.Errorf("the file was parsed again (%d reads)", n)
	}

	// Nothing is kept once landed: new content under the name is read.
	writeFile(t, dir, "a.pdf", "%PDF-fake-22")
	lookTwice(c)
	wantCounts(t, rec, "1/0", "1/0")
}

func TestHaveEmptySHA(t *testing.T) {
	c, _ := newTestCore(t)
	c.AddFiles([]string{t.TempDir()}) // an error entry, with no SHA
	if ok, err := c.have(""); ok || err != nil {
		t.Errorf("have(\"\") = %v, %v; want false", ok, err)
	}
}

// readings returns the folder:reading events so far.
func readings(rec *recorder) []bool {
	var out []bool
	for _, e := range rec.all() {
		if e.name == "folder:reading" {
			out = append(out, e.data.(bool))
		}
	}
	return out
}

// TestFolderReading: the page hears about a new file from the look that first
// sees it, and is told finex is done after the look's result.
func TestFolderReading(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	c.lookFolder()
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	writeFile(t, dir, "note.txt", "never read")
	c.lookFolder()
	if got := readings(rec); !slices.Equal(got, []bool{true}) {
		t.Fatalf("folder:reading = %v after the first sight, want true", got)
	}
	c.lookFolder()
	c.lookFolder()
	evs := rec.all()
	if got := readings(rec); !slices.Equal(got, []bool{true, false}) || evs[len(evs)-1].name != "folder:reading" {
		t.Errorf("folder:reading = %v, last event %q; want true, then false after the result", got, evs[len(evs)-1].name)
	}

	// Choosing another folder ends it, since nothing reads the old one any more.
	writeFile(t, dir, "b.pdf", "%PDF-fake-2")
	c.lookFolder()
	if _, err := c.SetStatementFolder(""); err != nil {
		t.Fatal(err)
	}
	if got := readings(rec); !slices.Equal(got, []bool{true, false, true, false}) {
		t.Errorf("folder:reading = %v after turning the folder off, want it ended", got)
	}
}

// TestFolderReadingAfterRestart: every file looks new at start, so only one
// that has to be parsed counts.
func TestFolderReadingAfterRestart(t *testing.T) {
	c, _, dir := folderCore(t, nil)
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	lookTwice(c)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c, rec := bootTestCore(t, parsers.Registry(), c.cfg)
	c.loading.Wait()
	lookTwice(c)
	if got := readings(rec); len(got) != 0 {
		t.Errorf("folder:reading = %v for a file already taken, want none", got)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "b.pdf", "%PDF-fake-2")
	c, rec = bootTestCore(t, parsers.Registry(), c.cfg)
	c.loading.Wait()
	lookTwice(c)
	if got := readings(rec); !slices.Equal(got, []bool{true, false}) {
		t.Errorf("folder:reading = %v for a file added while finex was closed, want true, false", got)
	}
}

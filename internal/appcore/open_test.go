package appcore

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finex/internal/ledger"
)

// shiftedPDF makes data starting "%PDF-shifted" read as the fake's first
// statement with its period ending a day later, as a second download of it
// can.
func shiftedPDF(cfg *Config) {
	pdf := cfg.PDF
	cfg.PDF = func(ctx context.Context, data []byte, mode string) (string, error) {
		text, err := pdf(ctx, data, mode)
		if bytes.HasPrefix(data, []byte("%PDF-shifted")) {
			text = strings.ReplaceAll(text, "TO MAY 06", "TO MAY 07")
		}
		return text, err
	}
}

// writeFile writes data to name in dir and returns its path.
func writeFile(t *testing.T, dir, name, data string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestKnownOnCard(t *testing.T) {
	c, _ := newTestCore(t, shiftedPDF)
	addTestAccount(t, c, rbcAccount)
	addVisas(t, c, "visa-b")
	want := func(step string, v FileView, known int) {
		t.Helper()
		if len(v.Statements) != 1 || v.Statements[0].Known != known {
			t.Errorf("%s: %+v, want %d known rows", step, v, known)
		}
	}
	again := writeFile(t, t.TempDir(), "again.pdf", "%PDF-shifted")
	v := c.AddFiles([]string{again})[0]
	want("nothing stored", v, 0)
	commitOne(t, c, writePDFs(t, 1)[0])
	want("another file committed", pendingBySHA(c, v.SHA)[0], 4)
	edited, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: "visa-b"}})
	if err != nil {
		t.Fatal(err)
	}
	want("other account picked", edited, 0)
	if err := c.DiscardFile(v.ID); err != nil {
		t.Fatal(err)
	}
	want("listed again", c.AddFiles([]string{again})[0], 4)
}

// TestOpenTargets commits a dropped file and a zip entry, then asks for each
// as listed and as stored, and checks every refusal.
func TestOpenTargets(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	pdf := writePDFs(t, 1)[0]
	z := writeZip(t, "docs.zip", []zipEntry{pdfEntry("in/a.pdf", 2)})
	views := c.AddFiles([]string{pdf, z})
	sources := []ledger.FileSource{{Path: pdf}, {Path: z, Entry: "in/a.pdf"}}
	want := []OpenTarget{{Path: pdf}, {Path: z, Select: true}}
	for i, v := range views {
		if !v.CanOpen || v.Auto {
			t.Errorf("%s: CanOpen %v, Auto %v; want true, false", v.Name, v.CanOpen, v.Auto)
		}
		if got, err := c.ListedTarget(v.ID); err != nil || got != want[i] {
			t.Errorf("ListedTarget(%s) = %+v, %v; want %+v", v.Name, got, err, want[i])
		}
		if _, err := c.CommitFile(v.SHA); err != nil {
			t.Fatal(err)
		}
		if got, err := c.StoredTarget(v.SHA); err != nil || got != want[i] {
			t.Errorf("StoredTarget(%s) = %+v, %v; want %+v", v.Name, got, err, want[i])
		}
		if rec, _, err := c.led.FileBySHA(v.SHA); err != nil || rec.FileSource != sources[i] {
			t.Errorf("stored source of %s = %+v, %v; want %+v", v.Name, rec.FileSource, err, sources[i])
		}
	}
	d, err := c.WalletDetail(rbcAccount.ID)
	if err != nil || len(d.Statements) != 2 || !d.Statements[0].CanOpen || d.Statements[0].Auto {
		t.Errorf("WalletDetail = %+v, %v; want statements that can be opened", d.Statements, err)
	}

	odd := writeFile(t, t.TempDir(), "odd.txt", "%PDF-fake-3")
	text := c.AddFiles([]string{odd})[0]
	ingestFixture(t, c, writePDFs(t, 4)[3]) // stored with no source
	if d, err := c.WalletDetail(rbcAccount.ID); err != nil || len(d.Statements) != 3 || d.Statements[0].CanOpen {
		t.Errorf("newest statement = %+v, %v; want one that can't be opened", d.Statements, err)
	}
	if got := pendingBySHA(c, views[1].SHA); len(got) != 1 || !got[0].CanOpen {
		t.Errorf("committed card = %+v, want it to open still", got)
	}

	changed := "%PDF-fake-1 and more"
	if err := os.WriteFile(pdf, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(z, zipBytes(t, []zipEntry{pdfEntry("in/a.pdf", 9)}), 0o644); err != nil {
		t.Fatal(err)
	}
	stored := func(sha string) error { _, err := c.StoredTarget(sha); return err }
	listed := func(id string) error { _, err := c.ListedTarget(id); return err }
	refuse := func(step string, err error, want string) {
		t.Helper()
		if err == nil || err.Error() != want {
			t.Errorf("%s: error = %v, want %q", step, err, want)
		}
	}
	refuse("changed file", listed(views[0].ID), "The file at "+pdf+" has changed since finex read it.")
	refuse("changed zip", stored(views[1].SHA), "The file at "+z+" has changed since finex read it.")
	if err := os.Remove(pdf); err != nil {
		t.Fatal(err)
	}
	refuse("missing file", stored(views[0].SHA), "This file isn't at "+pdf+" any more.")
	refuse("unknown ID", listed("f999"), "This file isn't in the list.")
	refuse("empty ID", listed(""), "This file isn't in the list.")
	refuse("unknown SHA", stored("nope"), "This file isn't in the ledger any more.")
	refuse("empty SHA", stored(""), "This file isn't in the ledger any more.")
	refuse("no stored path", stored(ledger.FileSHA([]byte("%PDF-fake-4"))), "finex didn't keep where this file was.")
	refuse("other extension", listed(text.ID), "finex can't open this type of file.")
}

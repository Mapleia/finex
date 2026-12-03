package appcore

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// zipEntry is one entry of a synthetic zip; a name ending in "/" is a folder.
type zipEntry struct {
	name     string
	data     []byte
	deflated bool // else stored
}

// pdfEntry is an entry the PDF fake reads; n makes its bytes distinct.
func pdfEntry(name string, n int) zipEntry {
	return zipEntry{name: name, data: fmt.Appendf(nil, "%%PDF-fake-%d", n)}
}

// zipBytes builds a zip holding entries, stored uncompressed.
func zipBytes(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		method := zip.Store
		if e.deflated {
			method = zip.Deflate
		}
		f, err := w.CreateHeader(&zip.FileHeader{Name: e.name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// writeZip writes a zip of entries named name in a new folder and returns its path.
func writeZip(t *testing.T, name string, entries []zipEntry) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, zipBytes(t, entries), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func viewNames(vs []FileView) string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Name)
	}
	return strings.Join(out, "|")
}

func TestAddFilesZipExpandsInPlace(t *testing.T) {
	c, rec := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	first := writePDFs(t, 1)[0] // statement-1.pdf, bytes %PDF-fake-1
	z := writeZip(t, "DOCS.ZIP", []zipEntry{pdfEntry("a.pdf", 2), pdfEntry("b.pdf", 3)})
	last := writePDFs(t, 4)[3]
	views := c.AddFiles([]string{first, z, last})
	want := "statement-1.pdf|DOCS.ZIP › a.pdf|DOCS.ZIP › b.pdf|statement-4.pdf"
	if got := viewNames(views); got != want {
		t.Fatalf("names = %q, want %q", got, want)
	}
	for _, v := range views {
		if v.Status != "balanced" || v.SHA == "" {
			t.Errorf("%s: status %q (%s), sha %q; want balanced with a sha", v.Name, v.Status, v.Message, v.SHA)
		}
	}
	// Parsers read hints from the file name, which is the entry's alone.
	c.mu.Lock()
	_, e := c.entry(views[1].SHA)
	c.mu.Unlock()
	if e == nil || e.preview.Name != "a.pdf" {
		t.Errorf("stored entry = %+v, want a preview named a.pdf", e)
	}
	if n := len(rec.all()); n != 8 {
		t.Errorf("%d file:prepared events, want 8: reading, then read", n)
	}
	if got := c.PendingFiles(); len(got) != 4 {
		t.Errorf("PendingFiles has %d entries, want 4", len(got))
	}
}

func TestAddFilesZipFlattensFolders(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	z := writeZip(t, "docs.zip", []zipEntry{pdfEntry("2024/Q1/x.pdf", 1), pdfEntry(`2024\Q2\y.pdf`, 2)})
	views := c.AddFiles([]string{z})
	if got := viewNames(views); got != "docs.zip › x.pdf|docs.zip › y.pdf" {
		t.Errorf("names = %q", got)
	}
}

func TestAddFilesZipSkipsQuietly(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	z := writeZip(t, "docs.zip", []zipEntry{
		{name: "folder/"},
		pdfEntry("__MACOSX/._a.pdf", 7),
		pdfEntry("__MACOSX/sub/b.pdf", 8),
		pdfEntry(".DS_Store", 9),
		pdfEntry("folder/.hidden.pdf", 10),
		pdfEntry("folder/a.pdf", 1),
	})
	views := c.AddFiles([]string{z})
	if len(views) != 1 || views[0].Name != "docs.zip › a.pdf" || views[0].Status != "balanced" {
		t.Errorf("views = %+v, want only docs.zip › a.pdf", views)
	}
}

func TestAddFilesZipInsideZip(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	inner := zipBytes(t, []zipEntry{pdfEntry("a.pdf", 5)})
	z := writeZip(t, "docs.zip", []zipEntry{{name: "inner.ZIP", data: inner}, pdfEntry("a.pdf", 1)})
	views := c.AddFiles([]string{z})
	if len(views) != 2 {
		t.Fatalf("got %d views, want 2", len(views))
	}
	if v := views[0]; v.Name != "docs.zip › inner.ZIP" || v.Status != "error" || v.SHA != "" ||
		v.Message != "A zip inside a zip isn't opened. Unzip it first." {
		t.Errorf("nested view = %+v", v)
	}
	if views[1].Status != "balanced" {
		t.Errorf("the other entry: %+v, want balanced", views[1])
	}
}

func TestAddFilesZipTooManyEntries(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	var entries []zipEntry
	for i := range maxZipEntries + 1 {
		entries = append(entries, pdfEntry(fmt.Sprintf("f%d.pdf", i), i))
	}
	views := c.AddFiles([]string{writeZip(t, "big.zip", entries)})
	if len(views) != 1 || views[0].Name != "big.zip" || views[0].Status != "error" ||
		views[0].Message != "The zip holds more than 500 files." || views[0].SHA != "" {
		t.Fatalf("views = %+v, want one error named big.zip", views)
	}
	// The limit itself is allowed.
	views = c.AddFiles([]string{writeZip(t, "edge.zip", entries[:maxZipEntries])})
	if len(views) != maxZipEntries || views[0].Status != "balanced" {
		t.Errorf("500 entries: %d views, first %+v; want 500 balanced", len(views), views[0])
	}
}

func TestAddFilesZipTooLarge(t *testing.T) {
	old := maxZipBytes
	t.Cleanup(func() { maxZipBytes = old })
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	// Zeros deflate to a few bytes, so the declared size is what trips the limit, not the file's.
	a := zipEntry{name: "a.pdf", data: append([]byte("%PDF-fake-1"), make([]byte, 5000)...), deflated: true}
	b := zipEntry{name: "b.pdf", data: append([]byte("%PDF-fake-2"), make([]byte, 5000)...), deflated: true}
	z := writeZip(t, "heavy.zip", []zipEntry{a, b})
	total := int64(len(a.data) + len(b.data))
	maxZipBytes = total - 1
	views := c.AddFiles([]string{z})
	if len(views) != 1 || views[0].Name != "heavy.zip" || views[0].Status != "error" ||
		views[0].Message != "The zip unpacks to more than 200 MB." {
		t.Fatalf("views = %+v, want one size error", views)
	}
	maxZipBytes = total
	views = c.AddFiles([]string{z})
	if len(views) != 2 || views[0].Status != "balanced" {
		t.Errorf("zip at the limit: %+v, want two balanced", views)
	}
}

func TestAddFilesZipEntryLargerThanDeclared(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	b := zipBytes(t, []zipEntry{pdfEntry("a.pdf", 1)})
	// Make the central directory declare 4 bytes for an 11-byte entry.
	i := bytes.Index(b, []byte("PK\x01\x02"))
	if i < 0 {
		t.Fatal("no central directory")
	}
	binary.LittleEndian.PutUint32(b[i+24:], 4)
	p := filepath.Join(t.TempDir(), "liar.zip")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	views := c.AddFiles([]string{p})
	if len(views) != 1 || views[0].Status != "error" || views[0].SHA != "" || views[0].Name != "liar.zip › a.pdf" {
		t.Errorf("views = %+v, want an error for the entry", views)
	}
}

func TestAddFilesZipCorrupt(t *testing.T) {
	c, _ := newTestCore(t)
	p := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(p, []byte("this is not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	views := c.AddFiles([]string{p})
	if len(views) != 1 || views[0].Name != "bad.zip" || views[0].Status != "error" ||
		!strings.Contains(views[0].Message, "not a valid zip file") || strings.Contains(views[0].Message, "\n") {
		t.Errorf("views = %+v, want one archive/zip error", views)
	}
}

func TestAddFilesZipEmpty(t *testing.T) {
	c, _ := newTestCore(t)
	onlySkipped := writeZip(t, "skipped.zip", []zipEntry{{name: "folder/"}, pdfEntry(".hidden", 1)})
	for _, p := range []string{onlySkipped, writeZip(t, "none.zip", nil)} {
		views := c.AddFiles([]string{p})
		if len(views) != 1 || views[0].Status != "error" || views[0].Message != "The zip has no files to import." ||
			views[0].Name != filepath.Base(p) {
			t.Errorf("%s: views = %+v, want one empty-zip error", filepath.Base(p), views)
		}
	}
}

func TestAddFilesZipTwiceIsDuplicates(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	z := writeZip(t, "docs.zip", []zipEntry{pdfEntry("a.pdf", 1), pdfEntry("b.pdf", 2)})
	views := c.AddFiles([]string{z, z})
	if len(views) != 4 {
		t.Fatalf("got %d views, want 4", len(views))
	}
	for i, want := range []string{"balanced", "balanced", "duplicate", "duplicate"} {
		if views[i].Status != want {
			t.Errorf("views[%d] = %s, want %s", i, views[i].Status, want)
		}
	}
	if !strings.Contains(views[2].Message, `"docs.zip › a.pdf"`) {
		t.Errorf("duplicate Message %q doesn't name the first copy", views[2].Message)
	}
	// Committed, then dropped again: the ledger refuses each file.
	for _, v := range views[:2] {
		if _, err := c.CommitFile(v.SHA); err != nil {
			t.Fatal(err)
		}
	}
	again := c.AddFiles([]string{z})
	if len(again) != 2 {
		t.Fatalf("re-drop gave %d views, want 2", len(again))
	}
	for _, v := range again {
		if v.Status != "duplicate" || !strings.Contains(v.Message, "already in the ledger") {
			t.Errorf("re-drop of a committed zip: %s %q, want duplicate in the ledger", v.Status, v.Message)
		}
	}
}

func TestAddFilesZipFileEqualsDroppedFile(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	pdf := writePDFs(t, 1)[0] // %PDF-fake-1
	z := writeZip(t, "docs.zip", []zipEntry{pdfEntry("copy.pdf", 1), pdfEntry("other.pdf", 2)})
	views := c.AddFiles([]string{pdf, z})
	if len(views) != 3 || views[0].Status != "balanced" || views[1].Status != "duplicate" || views[2].Status != "balanced" {
		t.Fatalf("views = %+v; want balanced, duplicate, balanced", views)
	}
	if !strings.Contains(views[1].Message, `"statement-1.pdf"`) {
		t.Errorf("duplicate Message %q doesn't name the dropped file", views[1].Message)
	}
	// The other way round, in a fresh list.
	c2, _ := newTestCore(t)
	addTestAccount(t, c2, rbcAccount)
	views = c2.AddFiles([]string{z, pdf})
	if len(views) != 3 || views[0].Status != "balanced" || views[2].Status != "duplicate" {
		t.Errorf("zip first: views = %+v; want balanced first, duplicate last", views)
	}
}

func TestZipEntryKeepsNameAfterEdit(t *testing.T) {
	c, _ := newTestCore(t)
	z := writeZip(t, "x.zip", []zipEntry{pdfEntry("a.pdf", 1)})
	v := c.AddFiles([]string{z})[0]
	if v.Status != "needs-account" {
		t.Fatalf("status %q, want needs-account", v.Status)
	}
	addTestAccount(t, c, rbcAccount)
	got, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0, AccountID: rbcAccount.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "balanced" || got.Name != "x.zip › a.pdf" {
		t.Errorf("returned view = %s %q, want balanced x.zip › a.pdf", got.Status, got.Name)
	}
	if kept := pendingBySHA(c, v.SHA); len(kept) != 1 || kept[0].Name != "x.zip › a.pdf" {
		t.Errorf("stored view = %+v, want the name x.zip › a.pdf", kept)
	}
}

func TestZipEntryKeepsNameWhenRevised(t *testing.T) {
	c, _ := newTestCore(t)
	z := writeZip(t, "x.zip", []zipEntry{pdfEntry("a.pdf", 1)})
	v := c.AddFiles([]string{z})[0]
	addTestAccount(t, c, rbcAccount) // PendingFiles revises the file against it
	got := pendingBySHA(c, v.SHA)
	if len(got) != 1 || got[0].Name != "x.zip › a.pdf" || len(got[0].Statements[0].Candidates) != 1 {
		t.Errorf("PendingFiles = %+v, want x.zip › a.pdf, revised with one candidate", got)
	}
}

// bombMethod is a made-up zip method: deflate that counts the bytes it hands out.
const bombMethod = 99

var (
	bombRegister sync.Once
	bombServed   atomic.Int64
)

type countingReader struct{ io.ReadCloser }

func (r countingReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	bombServed.Add(int64(n))
	return n, err
}

func TestAddFilesZipBombEntryStopsEarly(t *testing.T) {
	bombRegister.Do(func() {
		zip.RegisterDecompressor(bombMethod, func(r io.Reader) io.ReadCloser { return countingReader{flate.NewReader(r)} })
	})
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	w.RegisterCompressor(bombMethod, func(out io.Writer) (io.WriteCloser, error) { return flate.NewWriter(out, flate.BestCompression) })
	f, err := w.CreateHeader(&zip.FileHeader{Name: "bomb.pdf", Method: bombMethod})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(make([]byte, 1<<20)); err != nil { // 1 MB of zeros, about 1 KB deflated
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	i := bytes.Index(b, []byte("PK"))
	binary.LittleEndian.PutUint32(b[i+24:], 1<<10) // declare 1 KB
	p := filepath.Join(t.TempDir(), "bomb.zip")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	bombServed.Store(0)
	views := c.AddFiles([]string{p})
	if len(views) != 1 || views[0].Status != "error" || views[0].SHA != "" || views[0].Name != "bomb.zip › bomb.pdf" {
		t.Fatalf("views = %+v, want one error for the entry", views)
	}
	if n := bombServed.Load(); n == 0 || n > 64<<10 {
		t.Errorf("decompressor served %d bytes, want some but far fewer than 1 MB", n)
	}
}

func TestAddFilesZipFileOverLimitIsNotRead(t *testing.T) {
	old := maxZipBytes
	t.Cleanup(func() { maxZipBytes = old })
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := writeZip(t, "big.zip", []zipEntry{pdfEntry("a.pdf", 1)}) // declares 11 bytes
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	maxZipBytes = info.Size() - 1
	views := c.AddFiles([]string{p})
	if len(views) != 1 || views[0].Name != "big.zip" || views[0].Status != "error" ||
		views[0].Message != "The zip unpacks to more than 200 MB." {
		t.Fatalf("views = %+v, want one size error", views)
	}
	maxZipBytes = info.Size()
	if views = c.AddFiles([]string{p}); len(views) != 1 || views[0].Status != "balanced" {
		t.Errorf("zip file at the limit: %+v, want balanced", views)
	}
}

func TestRetryFileReadsZipEntryAgain(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	z := writeZip(t, "docs.zip", []zipEntry{pdfEntry("a.pdf", 1), {name: "b.pdf", data: []byte("not a statement")}})
	views := c.AddFiles([]string{z})
	if !failedStatus(views[1]) {
		t.Fatalf("b.pdf = %+v, want a failure", views[1])
	}
	if err := os.WriteFile(z, zipBytes(t, []zipEntry{pdfEntry("a.pdf", 1), pdfEntry("b.pdf", 2)}), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := c.RetryFile(views[1].ID)
	if err != nil || got.Status != "balanced" || got.Name != "docs.zip › b.pdf" {
		t.Fatalf("retried = %+v, %v; want docs.zip › b.pdf balanced", got, err)
	}
}

// A retried zip entry whose zip now fails, or no longer holds it, says so.
func TestRetryFileZipEntryGone(t *testing.T) {
	c, _ := newTestCore(t)
	z := writeZip(t, "docs.zip", []zipEntry{pdfEntry("a.pdf", 1), {name: "b.pdf", data: []byte("not a statement")}})
	v := c.AddFiles([]string{z})[1]
	for _, tc := range []struct {
		data []byte
		want string
	}{
		{[]byte("this is not a zip"), "Zip: not a valid zip file."},
		{zipBytes(t, []zipEntry{pdfEntry("a.pdf", 1)}), "This file is no longer in the zip."},
	} {
		if err := os.WriteFile(z, tc.data, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := c.RetryFile(v.ID); err != nil || got.Status != "error" || got.Message != tc.want || got.Name != "docs.zip › b.pdf" {
			t.Errorf("RetryFile = %+v, %v; want error %q on docs.zip › b.pdf", got, err, tc.want)
		}
	}
}

func TestRetryFileWholeZip(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	p := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(p, []byte("this is not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := c.AddFiles([]string{p})[0]
	if err := os.WriteFile(p, zipBytes(t, []zipEntry{pdfEntry("a.pdf", 1), pdfEntry("b.pdf", 2)}), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := c.RetryFile(v.ID); err != nil || got.Status != "error" || !strings.Contains(got.Message, "2 files") {
		t.Errorf("RetryFile = %+v, %v; want the entry to say the zip holds 2 files", got, err)
	}
	if err := os.WriteFile(p, zipBytes(t, []zipEntry{pdfEntry("a.pdf", 1)}), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := c.RetryFile(v.ID)
	if err != nil || got.Status != "balanced" || got.Name != "bad.zip › a.pdf" {
		t.Errorf("retried = %+v, %v; want bad.zip › a.pdf balanced", got, err)
	}
}

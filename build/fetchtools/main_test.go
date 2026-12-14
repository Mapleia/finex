package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const testEntry = "tool-1.0/bin64/tool.exe"

var testExe = []byte("synthetic exe bytes")

// serveZip starts a TLS server that serves a zip holding entries, and returns
// a pin for testEntry (hashed from testExe), a client that trusts the server,
// and the number of requests the server has seen.
func serveZip(t *testing.T, entries map[string][]byte) (pin, *http.Client, *atomic.Int32) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(testExe)
	return pin{URL: srv.URL + "/tool.zip", Entry: testEntry, SHA256: hex.EncodeToString(sum[:])}, srv.Client(), &hits
}

// wantOnly fails unless dir holds exactly the named files (no partial files).
func wantOnly(t *testing.T, dir string, names ...string) {
	t.Helper()
	got, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var have []string
	for _, e := range got {
		have = append(have, e.Name())
	}
	if strings.Join(have, ",") != strings.Join(names, ",") {
		t.Fatalf("bin dir holds %v, want %v", have, names)
	}
}

func TestFetchWritesVerifiedFile(t *testing.T) {
	p, c, _ := serveZip(t, map[string][]byte{testEntry: testExe, "tool-1.0/readme.txt": []byte("x")})
	dir := filepath.Join(t.TempDir(), "bin") // fetch creates it
	if err := fetch(c, p, dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "tool.exe"))
	if err != nil || !bytes.Equal(got, testExe) {
		t.Fatalf("tool.exe = %q, %v", got, err)
	}
	wantOnly(t, dir, "tool.exe")
}

func TestFetchRefusesBadHash(t *testing.T) {
	p, c, _ := serveZip(t, map[string][]byte{testEntry: []byte("tampered")})
	dir := t.TempDir()
	err := fetch(c, p, dir)
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("err = %v, want a sha256 mismatch", err)
	}
	wantOnly(t, dir)
}

func TestFetchSkipsGoodExisting(t *testing.T) {
	p, c, hits := serveZip(t, map[string][]byte{testEntry: testExe})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tool.exe"), testExe, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fetch(c, p, dir); err != nil {
		t.Fatal(err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server saw %d requests, want 0", n)
	}
}

func TestFetchReplacesBadExisting(t *testing.T) {
	p, c, hits := serveZip(t, map[string][]byte{testEntry: testExe})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tool.exe"), []byte("stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fetch(c, p, dir); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "tool.exe"))
	if !bytes.Equal(got, testExe) || hits.Load() != 1 {
		t.Fatalf("tool.exe = %q after %d requests", got, hits.Load())
	}
	wantOnly(t, dir, "tool.exe")
}

func TestFetchMissingEntry(t *testing.T) {
	p, c, _ := serveZip(t, map[string][]byte{"tool-1.0/other.exe": testExe})
	dir := t.TempDir()
	err := fetch(c, p, dir)
	if err == nil || !strings.Contains(err.Error(), testEntry) {
		t.Fatalf("err = %v, want it to name %s", err, testEntry)
	}
	wantOnly(t, dir)
}

func TestFetchRefusesPlainHTTP(t *testing.T) {
	p, c, hits := serveZip(t, map[string][]byte{testEntry: testExe})
	p.URL = strings.Replace(p.URL, "https://", "http://", 1)
	dir := t.TempDir()
	if err := fetch(c, p, dir); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("err = %v, want an https refusal", err)
	}
	if hits.Load() != 0 {
		t.Fatal("fetch contacted the server")
	}
	wantOnly(t, dir)
}

func TestFetchRefusesBadHTTPStatus(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	err := fetch(srv.Client(), pin{URL: srv.URL + "/x.zip", Entry: testEntry, SHA256: "00"}, dir)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want the 404", err)
	}
	wantOnly(t, dir)
}

func TestFetchRefusesOversizeEntry(t *testing.T) {
	p, c, _ := serveZip(t, map[string][]byte{testEntry: bytes.Repeat([]byte("x"), 100)})
	old := maxEntry
	maxEntry = 99
	t.Cleanup(func() { maxEntry = old })
	dir := t.TempDir()
	if err := fetch(c, p, dir); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("err = %v, want a size refusal", err)
	}
	wantOnly(t, dir)
}

func TestFetchRefusesOversizeDownload(t *testing.T) {
	p, c, _ := serveZip(t, map[string][]byte{testEntry: testExe})
	old := maxZip
	maxZip = 10
	t.Cleanup(func() { maxZip = old })
	dir := t.TempDir()
	if err := fetch(c, p, dir); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("err = %v, want a size refusal", err)
	}
	wantOnly(t, dir)
}

func TestFetchFailureRemovesBadExisting(t *testing.T) {
	p, c, _ := serveZip(t, map[string][]byte{"tool-1.0/other.exe": testExe}) // no entry: the fetch fails
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tool.exe"), []byte("stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fetch(c, p, dir); err == nil {
		t.Fatal("fetch succeeded")
	}
	wantOnly(t, dir)
}

func TestFetchRefusesRedirectToHTTP(t *testing.T) {
	plain := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(plain.Close)
	srv := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	err := fetch(srv.Client(), pin{URL: srv.URL + "/x.zip", Entry: testEntry, SHA256: "00"}, dir)
	if err == nil || !strings.Contains(err.Error(), "not https") {
		t.Fatalf("err = %v, want an https refusal", err)
	}
}

func TestRunRefusesEmptyDeps(t *testing.T) {
	deps := filepath.Join(t.TempDir(), "deps.json")
	if err := os.WriteFile(deps, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(deps, t.TempDir()); err == nil || !strings.Contains(err.Error(), "no tools") {
		t.Fatalf("err = %v, want a no-tools refusal", err)
	}
}

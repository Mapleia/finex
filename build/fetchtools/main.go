// Command fetchtools installs the pinned external tools listed in deps.json:
//
//	go run ./build/fetchtools deps.json bin
//
// Each tool is a zip download; the pin's entry is extracted into the bin
// directory under its own file name, and only after its sha256 matches. The
// zip and the entry are held in memory, capped by maxZip and maxEntry.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Size caps, set well above the real xpdf pin (a ~20 MB zip, a ~2 MB exe).
// The zip isn't hash-pinned, only the extracted exe is, so without them a bad
// server could make the tool read without limit before the hash check.
// Variables so tests can lower them.
var (
	maxZip   int64 = 128 << 20
	maxEntry int64 = 32 << 20
)

// pin is one deps.json entry. SHA256 is the hash of the extracted file, not of
// the zip.
type pin struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	Entry   string `json:"entry"`
	SHA256  string `json:"sha256"`
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: fetchtools <deps.json> <bin dir>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "fetchtools:", err)
		os.Exit(1)
	}
}

// run installs every pin listed in the deps.json at depsPath into binDir.
func run(depsPath, binDir string) error {
	b, err := os.ReadFile(depsPath)
	if err != nil {
		return err
	}
	var pins map[string]pin
	if err := json.Unmarshal(b, &pins); err != nil {
		return fmt.Errorf("%s: %w", depsPath, err)
	}
	if len(pins) == 0 {
		return fmt.Errorf("%s lists no tools", depsPath)
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	for _, name := range slices.Sorted(maps.Keys(pins)) {
		if err := fetch(client, pins[name], binDir); err != nil {
			return fmt.Errorf("%s %s: %w", name, pins[name].Version, err)
		}
	}
	return nil
}

// fetch puts p's entry in binDir, downloading only when the file there doesn't
// already have p's hash. A file with the wrong hash is removed first, so a
// failed download can't leave it behind to be shipped. The verified exe is
// written through a temp file and renamed into place, so a failure leaves no
// partial file.
func fetch(client *http.Client, p pin, binDir string) error {
	if p.SHA256 == "" || p.Entry == "" {
		return fmt.Errorf("pin needs an entry and a sha256")
	}
	if u, err := url.Parse(p.URL); err != nil || u.Scheme != "https" {
		return fmt.Errorf("url %q must be https", p.URL)
	}
	dest := filepath.Join(binDir, path.Base(p.Entry))
	if b, err := os.ReadFile(dest); err == nil {
		if strings.EqualFold(hashHex(b), p.SHA256) {
			fmt.Println("up to date:", dest)
			return nil
		}
		if err := os.Remove(dest); err != nil {
			return err
		}
	}
	zipData, err := download(client, p.URL)
	if err != nil {
		return err
	}
	exe, err := extract(zipData, p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(binDir, "extract-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(exe)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dest)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	fmt.Println("installed:", dest)
	return nil
}

// download returns the body of a GET of from, refusing more than maxZip bytes
// and any redirect that leaves https.
func download(client *http.Client, from string) ([]byte, error) {
	c := *client
	c.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if r.URL.Scheme != "https" {
			return fmt.Errorf("redirect to %s is not https", r.URL)
		}
		return nil
	}
	resp, err := c.Get(from)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", from, resp.Status)
	}
	return readCapped(resp.Body, maxZip, "download")
}

// extract returns p.Entry from the zip if its sha256 matches p.SHA256.
func extract(zipData []byte, p pin) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	zf, err := zr.Open(p.Entry)
	if err != nil {
		return nil, fmt.Errorf("zip has no entry %s", p.Entry)
	}
	defer zf.Close()
	exe, err := readCapped(zf, maxEntry, p.Entry)
	if err != nil {
		return nil, err
	}
	if got := hashHex(exe); !strings.EqualFold(got, p.SHA256) {
		return nil, fmt.Errorf("sha256 mismatch for %s: got %s, want %s", p.Entry, got, p.SHA256)
	}
	return exe, nil
}

// readCapped reads all of r, failing if it holds more than limit bytes.
func readCapped(r io.Reader, limit int64, what string) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", what, limit)
	}
	return b, nil
}

// hashHex returns the hex sha256 of b.
func hashHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

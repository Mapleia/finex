// Command fetchtools installs the pinned external tools listed in deps.json:
//
//	go run ./build/fetchtools deps.json bin
//
// Each tool is a zip download; the pin's entry is extracted into the bin
// directory under its own file name, and only after its sha256 matches.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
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
	client := &http.Client{Timeout: 5 * time.Minute}
	names := make([]string, 0, len(pins))
	for name := range pins {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := fetch(client, pins[name], binDir); err != nil {
			return fmt.Errorf("%s %s: %w", name, pins[name].Version, err)
		}
	}
	return nil
}

// fetch puts p's entry in binDir, downloading only when the file there doesn't
// already have p's hash. It writes through temp files in binDir and renames the
// verified result into place, so a failure leaves no partial file behind.
func fetch(client *http.Client, p pin, binDir string) error {
	if p.SHA256 == "" || p.Entry == "" {
		return fmt.Errorf("pin needs an entry and a sha256")
	}
	if u, err := url.Parse(p.URL); err != nil || u.Scheme != "https" {
		return fmt.Errorf("url %q must be https", p.URL)
	}
	dest := filepath.Join(binDir, path.Base(p.Entry))
	if got, err := hashFile(dest); err == nil && strings.EqualFold(got, p.SHA256) {
		fmt.Println("up to date:", dest)
		return nil
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	zipPath, err := download(client, p.URL, binDir)
	if err != nil {
		return err
	}
	defer os.Remove(zipPath)
	exePath, err := extract(zipPath, p, binDir)
	if err != nil {
		return err
	}
	if err := os.Rename(exePath, dest); err != nil {
		os.Remove(exePath)
		return err
	}
	fmt.Println("installed:", dest)
	return nil
}

// download saves from to a new temp file in dir and returns its path. The file
// is removed on failure.
func download(client *http.Client, from, dir string) (string, error) {
	resp, err := client.Get(from)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", from, resp.Status)
	}
	f, err := os.CreateTemp(dir, "download-*.zip")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// extract copies p.Entry out of the zip into a temp file in dir and returns
// its path if the sha256 matches. The temp file is removed on any failure.
func extract(zipPath string, p pin, dir string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("open zip: %w", err)
	}
	defer zr.Close()
	zf, err := zr.Open(p.Entry)
	if err != nil {
		return "", fmt.Errorf("zip has no entry %s", p.Entry)
	}
	defer zf.Close()
	out, err := os.CreateTemp(dir, "extract-*.tmp")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), zf)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, p.SHA256) {
			err = fmt.Errorf("sha256 mismatch for %s: got %s, want %s", p.Entry, got, p.SHA256)
		}
	}
	if err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

// hashFile returns the hex sha256 of the file at name.
func hashFile(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

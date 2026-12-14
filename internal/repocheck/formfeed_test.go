// Package repocheck holds tests that scan the repository's tracked files. It
// has no non-test code.
//
// A backslash followed by f is a form feed in many tools and in Go and
// TypeScript string literals, so a Windows path like "backups\finex-reset-"
// silently loses its backslash. These tests fail on a form feed byte in any
// tracked text file, and on that escape in Go and TypeScript source.
package repocheck

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// formFeedEscape is a backslash and an f, built here so this file doesn't hold it.
var formFeedEscape = []byte{'\\', 'f'}

// skippedDirs are directory names whose files may hold form feeds: sample
// statements, dependencies, upstream files kept byte for byte and tsc output.
var skippedDirs = []string{"testdata", "node_modules", "third_party", "js"}

// hasEscape reports whether line has an f after an odd run of backslashes: a
// form feed escape. Lines that are only a // comment are exempt, since a path
// in a comment is prose.
func hasEscape(line []byte) bool {
	if bytes.HasPrefix(bytes.TrimSpace(line), []byte("//")) {
		return false
	}
	run := 0
	for _, b := range line {
		if b == 'f' && run%2 == 1 {
			return true
		}
		if b == '\\' {
			run++
		} else {
			run = 0
		}
	}
	return false
}

// hasFormFeed reports whether line holds a form feed byte.
func hasFormFeed(line []byte) bool { return bytes.IndexByte(line, 0x0c) >= 0 }

// badLines returns the 1-based lines of data that bad accepts.
func badLines(data []byte, bad func(line []byte) bool) []int {
	var lines []int
	for i, line := range bytes.Split(data, []byte("\n")) {
		if bad(line) {
			lines = append(lines, i+1)
		}
	}
	return lines
}

// skipped reports whether the slash-separated path sits under a skipped directory.
func skipped(path string) bool {
	dirs := strings.Split(path, "/")
	return slices.ContainsFunc(dirs[:len(dirs)-1], func(d string) bool { return slices.Contains(skippedDirs, d) })
}

// scan returns one message per form feed in the tracked file path with the
// given content. A binary file (one with a NUL byte) has none. Go and
// TypeScript files are also checked for the form feed escape.
func scan(path string, data []byte) []string {
	if skipped(path) || bytes.IndexByte(data, 0) >= 0 {
		return nil
	}
	var msgs []string
	for _, n := range badLines(data, hasFormFeed) {
		msgs = append(msgs, path+":"+strconv.Itoa(n)+": form feed byte (0x0C)")
	}
	if ext := filepath.Ext(path); ext == ".go" || ext == ".ts" {
		for _, n := range badLines(data, hasEscape) {
			msgs = append(msgs, path+":"+strconv.Itoa(n)+": backslash-f escape; write a double backslash for a path")
		}
	}
	return msgs
}

// TestScanFindsFormFeeds checks that scan can fail: each kind of bad input is
// reported with its line, and the exempt kinds are not.
func TestScanFindsFormFeeds(t *testing.T) {
	ff := "a\n\x0c\n"
	esc := "x := `${dir}" + string(formFeedEscape) + "inex`\n"
	for _, c := range []struct {
		path, data string
		want       []string
	}{
		{"docs/a.md", ff, []string{"docs/a.md:2: form feed byte (0x0C)"}},
		{"docs/a.md", esc, nil},                                                 // the escape matters only in source
		{"cmd/a.ts", "x = `${dir}" + `\\finex` + "`\n", nil},                    // an escaped backslash is right
		{"cmd/a.go", "// path is dir" + string(formFeedEscape) + "inex\n", nil}, // a comment is prose
		{"cmd/a.ts", esc, []string{"cmd/a.ts:1: backslash-f escape; write a double backslash for a path"}},
		{"internal/a.go", "ok\n" + esc, []string{"internal/a.go:2: backslash-f escape; write a double backslash for a path"}},
		{"internal/parsers/x/testdata/jan.txt", ff, nil},
		{"cmd/finex/frontend/node_modules/p/i.js", ff, nil},
		{"cmd/finex/frontend/js/app.js", ff, nil},
		{"cmd/finex/icon.ico", "\x00\x0c", nil},             // binary
		{"js", ff, []string{"js:2: form feed byte (0x0C)"}}, // a file named js is not the folder
	} {
		if got := scan(c.path, []byte(c.data)); !slices.Equal(got, c.want) {
			t.Errorf("scan(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// TestNoFormFeedsInTrackedFiles walks git's tracked files from the repo root.
func TestNoFormFeedsInTrackedFiles(t *testing.T) {
	root := filepath.Join("..", "..")
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	files := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if len(files) < 50 {
		t.Fatalf("git ls-files listed %d files; the walk checked nothing", len(files))
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(root, f))
		if errors.Is(err, fs.ErrNotExist) {
			continue // tracked but deleted in the working tree
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range scan(f, data) {
			t.Error(msg)
		}
	}
}

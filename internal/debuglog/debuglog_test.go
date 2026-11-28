package debuglog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPrintfAllowList: only Safe values are logged as written; an error is
// logged as its type.
func TestPrintfAllowList(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, true)
	err := errors.New(`file "x.pdf" -5.00`)
	l.Printf("commit %v: %d new, step %s, raw %d", err, Safe(3), Safe("parse"), 7)
	_, got, _ := strings.Cut(readLogs(t, dir), "msg=") // skip the timestamp
	want := `"commit *errors.errorString: 3 new, step parse, raw %!d(string=…)"`
	if strings.TrimSpace(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestSafeKinds: ints, int64s and named strings pass through as written. Safe
// rejects errors and composites at compile time, which a test can't show.
func TestSafeKinds(t *testing.T) {
	type step string
	dir := t.TempDir()
	l := New(dir, true)
	l.Printf("%d %d %s %s", Safe(3), Safe(int64(4)), Safe("parse"), Safe(step("read")))
	if got := readLogs(t, dir); !strings.Contains(got, `"3 4 parse read"`) {
		t.Errorf("Safe values not written as is:\n%s", got)
	}
}

func TestDisabledWritesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	l := New(dir, false)
	l.Printf("hello %d", 1)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("folder should be absent, stat err = %v", err)
	}
	l.SetEnabled(true)
	if !l.Enabled() {
		t.Error("Enabled() = false after SetEnabled(true)")
	}
	l.Printf("hello %d", 1)
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("folder should exist once enabled: %v", err)
	}
}

func TestNilLog(t *testing.T) {
	var l *Log
	l.SetEnabled(true)
	l.Printf("x %d", 1)
	if l.Enabled() || l.Dir() != "" {
		t.Error("nil Log should report disabled and no dir")
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"01", "02", "03", "04", "05", "06"} {
		name := filepath.Join(dir, "finex-202001"+d+"-000000.log")
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	New(dir, true)
	files, _ := filepath.Glob(filepath.Join(dir, "finex-*.log"))
	if len(files) != 4 {
		t.Errorf("%d files left; want 4", len(files))
	}
}

func readLogs(t *testing.T, dir string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "finex-*.log"))
	var sb strings.Builder
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
	}
	return sb.String()
}

// TestPrintfMasksProbes: a path in an error, a bare description and a long
// digit run never reach the log.
func TestPrintfMasksProbes(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, true)
	_, pathErr := os.ReadFile(`C:\Users\someone\Downloads\Sample Bank 2021-05-06.pdf`)
	l.Printf("read: %v", pathErr)
	l.Printf("row: %s", "SAMPLE CAFE TORONTO")
	l.Printf("account: %s", "1234-56-78901")
	got := readLogs(t, dir)
	for _, bad := range []string{"someone", "Sample Bank", "2021-05-06", "SAMPLE CAFE", "1234", "78901"} {
		if strings.Contains(got, bad) {
			t.Errorf("log leaks %q:\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "read: *fs.PathError") {
		t.Errorf("error type not logged:\n%s", got)
	}
}

package debuglog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	tests := []struct{ in, want string }{
		{"opening 47.30 + rows 45.28 = 92.58, statement says 92.58", "opening # + rows # = #, statement says #"},
		{`On 2021-04-12, "SHOP 0042": the balance after this row should be 12.00`, `On 2021-04-12, "…": the balance after this row should be #`},
		{`file "Visa Statement-4321 2021-05-06.pdf": statement 2 has no account`, `file "…": statement # has no account`},
		{`id "TRANSFER-123" is stored as -1.00 on 2024-01-02`, `id "…" is stored as # on 2024-01-02`},
		{"card …0001", "card …#"},
		{`quote "a \"b\" 9.99" then 5`, `quote "…" then #`},
	}
	for _, tt := range tests {
		if got := Redact(tt.in); got != tt.want {
			t.Errorf("Redact(%q) = %q; want %q", tt.in, got, tt.want)
		}
	}
}

func TestPrintfKeepsIntsRedactsRest(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, true)
	l.Printf("commit %s: %d new, step %s", errors.New(`file "x.pdf" -5.00`), 3, "parse")
	_, got, _ := strings.Cut(readLogs(t, dir), "msg=") // skip the timestamp
	for _, bad := range []string{"x.pdf", "5.00"} {
		if strings.Contains(got, bad) {
			t.Errorf("log leaks %q: %s", bad, got)
		}
	}
	if !strings.Contains(got, "3 new") {
		t.Errorf("log lost the count: %s", got)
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

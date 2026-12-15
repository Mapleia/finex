//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lookup(v string, found bool, err error) func() (string, bool, error) {
	return func() (string, bool, error) { return v, found, err }
}

func TestChooseDataDir(t *testing.T) {
	local := func() string { return `C:\fallback\finex` }
	good := t.TempDir()
	file := filepath.Join(good, "afile")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		lookup  func() (string, bool, error)
		want    string
		wantErr string // substring; empty means success
	}{
		{"value used", lookup(good, true, nil), good, ""},
		{"empty value falls back", lookup("", true, nil), `C:\fallback\finex`, ""},
		{"absent key falls back", lookup("", false, nil), `C:\fallback\finex`, ""},
		{"relative", lookup(`data\finex`, true, nil), "", `data\finex`},
		{"missing folder", lookup(filepath.Join(good, "nope"), true, nil), "", "nope"},
		{"a file", lookup(file, true, nil), "", "afile"},
		{"registry error", lookup("", false, errors.New("boom")), "", "boom"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := chooseDataDir(tc.lookup, local)
			if tc.wantErr == "" {
				if err != nil || got != tc.want {
					t.Fatalf("got %q, %v; want %q", got, err, tc.want)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to name %q", err, tc.wantErr)
			}
		})
	}
}

func TestChooseDataDirLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	if _, err := chooseDataDir(lookup(dir, true, nil), func() string { return "" }); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("the writable check left %d entries behind", len(left))
	}
}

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
	good := t.TempDir()
	file := filepath.Join(good, "afile")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	denied := func(string) error { return errors.New("denied") }
	tests := []struct {
		name    string
		lookup  func() (string, bool, error)
		probe   func(string) error // nil keeps the real probe
		want    string
		wantErr string // substring; empty means success
	}{
		{"value used, trailing separator dropped", lookup(good+`\`, true, nil), nil, good, ""},
		{"absent key falls back", lookup("", false, nil), nil, localDataDir(), ""},
		{"empty value", lookup("", true, nil), nil, "", "empty"},
		{"relative", lookup(`data\inner`, true, nil), nil, "", `data\inner`},
		{"missing folder", lookup(filepath.Join(good, "nope"), true, nil), nil, "", "can't be opened"},
		{"a file", lookup(file, true, nil), nil, "", "afile is not a folder"},
		{"not writable", lookup(good, true, nil), denied, "", good + " is not writable: denied"},
		{"registry error", lookup("", false, errors.New("boom")), nil, "", "boom"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.probe != nil {
				real := writeProbe
				writeProbe = tc.probe
				defer func() { writeProbe = real }()
			}
			got, err := chooseDataDir(tc.lookup)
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
	if _, err := chooseDataDir(lookup(dir, true, nil)); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("the writable check left %d entries behind", len(left))
	}
}

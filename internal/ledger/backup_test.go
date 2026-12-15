package ledger

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackupResetKeepsAndIsNeverPruned(t *testing.T) {
	l := openTemp(t)
	if err := l.AddAccount(stubRegistry(), validAccount()); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	reset, err := l.BackupReset(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := filepath.Base(reset), "finex-reset-20260102-030405.db"; got != want {
		t.Fatalf("reset backup name = %s, want %s", got, want)
	}
	// 25 export backups, newer than the reset one: pruning runs, reset stays.
	for i := range 25 {
		if _, err := l.Backup(dir, now.Add(time.Duration(i+1)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(reset); err != nil {
		t.Errorf("pruning removed %s: %v", filepath.Base(reset), err)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "finex-2*.db")); len(files) != 20 {
		t.Errorf("%d export backups remain, want 20", len(files))
	}
	b, err := Open(reset)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if got, err := b.Accounts(); err != nil || len(got) != 1 {
		t.Errorf("reset backup accounts = %v, %v; want 1", got, err)
	}
}

// TestCheckReadableCatchesCorruptTable corrupts the root page of the txns
// table in a copy. The copy still opens and its accounts still read, so only
// the integrity check can fail it.
func TestCheckReadableCatchesCorruptTable(t *testing.T) {
	l := openTemp(t)
	path, err := l.snapshot(t.TempDir(), "finex-reset-", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := checkReadable(path); err != nil {
		t.Fatalf("intact copy: %v", err)
	}
	var root, size int
	if err := l.db.QueryRow("SELECT rootpage FROM sqlite_master WHERE name = 'txns'").Scan(&root); err != nil {
		t.Fatal(err)
	}
	if err := l.db.QueryRow("PRAGMA page_size").Scan(&size); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(bytes.Repeat([]byte{0xFF}, size), int64(root-1)*int64(size)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := checkReadable(path); err == nil {
		t.Error("checkReadable passed a copy with a corrupt txns table")
	}
}

func TestBackupExportReset(t *testing.T) {
	l := openTemp(t)
	if err := l.AddAccount(stubRegistry(), validAccount()); err != nil {
		t.Fatal(err)
	}
	path, err := l.BackupExportReset(t.TempDir(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := filepath.Base(path), "finex-before-export-reset-20260102-030405.db"; got != want {
		t.Fatalf("backup name = %s, want %s", got, want)
	}
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if got, err := b.Accounts(); err != nil || len(got) != 1 {
		t.Errorf("backup accounts = %v, %v; want 1", got, err)
	}
}

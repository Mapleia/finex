package ledger

import (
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
	// A second one in the same second gets its own file.
	again, err := l.BackupReset(dir, now)
	if err != nil || again == reset {
		t.Fatalf("second BackupReset = %q, %v; want a new path", again, err)
	}
	// 25 export backups, newer than the reset one: pruning runs, reset stays.
	for i := range 25 {
		if _, err := l.Backup(dir, now.Add(time.Duration(i+1)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{reset, again} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("pruning removed %s: %v", filepath.Base(p), err)
		}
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

func TestBackupResetFailsInsteadOfWritingBadCopy(t *testing.T) {
	l := openTemp(t)
	dir := filepath.Join(t.TempDir(), "backups")
	if err := os.WriteFile(dir, []byte("x"), 0o644); err != nil { // a file where the folder belongs
		t.Fatal(err)
	}
	if p, err := l.BackupReset(dir, time.Now()); err == nil {
		t.Errorf("BackupReset into a file succeeded: %s", p)
	}
}

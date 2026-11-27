package ledger

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func userVersion(t *testing.T, l *Ledger) int {
	t.Helper()
	var v int
	if err := l.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOpenMigratesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "finex.db")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := userVersion(t, l); got != len(migrations) {
		t.Fatalf("user_version = %d, want %d", got, len(migrations))
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = Open(path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer l.Close()
	if got := userVersion(t, l); got != len(migrations) {
		t.Fatalf("user_version after reopen = %d, want %d", got, len(migrations))
	}
}

func TestOpenNewerSchemaRefuses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "finex.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	_, err = Open(path)
	if err == nil || !strings.Contains(err.Error(), "app is older than the data") {
		t.Fatalf("Open error = %v, want one saying the app is older than the data", err)
	}
}

func TestBackup(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(filepath.Join(dir, "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := l.AddAccount(stubRegistry(), validAccount()); err != nil {
		t.Fatal(err)
	}

	backups := filepath.Join(dir, "backups")
	start := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	var newest string
	for i := range 22 {
		if newest, err = l.Backup(backups, start.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}

	files, _ := filepath.Glob(filepath.Join(backups, "*.db"))
	if len(files) != 20 {
		t.Fatalf("%d backups remain, want 20", len(files))
	}
	for i := range 2 {
		gone := filepath.Join(backups, "finex-"+start.Add(time.Duration(i)*time.Second).Format("20060102-150405")+".db")
		if slices.Contains(files, gone) {
			t.Errorf("oldest backup %s was not removed", gone)
		}
	}

	b, err := Open(newest)
	if err != nil {
		t.Fatalf("open newest backup: %v", err)
	}
	defer b.Close()
	got, err := b.Accounts()
	if err != nil || len(got) != 1 || got[0].ID != validAccount().ID {
		t.Fatalf("backup accounts = %v, %v", got, err)
	}
}

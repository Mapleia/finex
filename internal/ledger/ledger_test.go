package ledger

import (
	"context"
	"database/sql"
	"os"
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

// foreign_keys, busy_timeout and journal_mode must hold on every pooled
// connection, not only the first one opened.
func TestPragmasOnEveryConnection(t *testing.T) {
	l := openTemp(t)
	l.db.SetMaxIdleConns(0) // each Conn below is closed on release, so the next one is brand new
	ctx := context.Background()
	for i := range 3 {
		conn, err := l.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var fk, busy int
		var mode string
		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
			t.Fatal(err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
			t.Fatal(err)
		}
		conn.Close()
		if fk != 1 || busy != 5000 || mode != "wal" {
			t.Errorf("connection %d: foreign_keys=%d busy_timeout=%d journal_mode=%q, want 1, 5000, wal", i, fk, busy, mode)
		}
	}
	if closed := l.db.Stats().MaxIdleClosed; closed < 3 {
		t.Errorf("only %d connections were closed on release, so the test did not use fresh connections", closed)
	}
}

func TestOpenPathWithURICharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a b#c%d.db")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("ledger not created at the requested path: %v", err)
	}
}

func TestBackupSameSecond(t *testing.T) {
	l := openTemp(t)
	dir := t.TempDir()
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	for range 3 {
		p, err := l.Backup(dir, now)
		if err != nil {
			t.Fatal(err)
		}
		if seen[p] {
			t.Fatalf("backup path %s returned twice", p)
		}
		seen[p] = true
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.db"))
	if len(files) != 3 {
		t.Fatalf("%d backups, want 3", len(files))
	}
}

func TestBackupNamedInUTC(t *testing.T) {
	l := openTemp(t)
	zone := time.FixedZone("JST", 9*3600)
	p, err := l.Backup(t.TempDir(), time.Date(2026, 11, 26, 8, 0, 0, 0, zone))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := filepath.Base(p), "finex-20261125-230000.db"; got != want {
		t.Errorf("backup name = %s, want %s", got, want)
	}
}

// Same-second backups sort after the plain name, so pruning treats them as
// newer: of 22 made in one second, the plain one and "-001" are the two to go.
func TestBackupPruneOrdersSameSecond(t *testing.T) {
	l := openTemp(t)
	dir := t.TempDir()
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	var paths []string
	for range 22 {
		p, err := l.Backup(dir, now)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	for i, p := range paths {
		_, err := os.Stat(p)
		if gone := err != nil; gone != (i < 2) {
			t.Errorf("backup %d (%s): removed = %v, want %v", i, filepath.Base(p), gone, i < 2)
		}
	}
}

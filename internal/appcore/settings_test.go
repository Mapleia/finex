package appcore

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"finex/internal/ledger"
)

// startOverCore returns a booted Core with the clock fixed at 2026-01-02T03:04:05Z.
func startOverCore(t *testing.T) *Core {
	t.Helper()
	c, _ := newTestCore(t, func(cfg *Config) {
		cfg.Now = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	})
	return c
}

func TestStartOverBacksUpThenEmpties(t *testing.T) {
	c := startOverCore(t)
	if _, err := c.SaveAccount(wiseForm()); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCategories([]string{"Rent"}); err != nil {
		t.Fatal(err)
	}
	ingestFixture(t, c, wiseFile)
	before, err := c.led.Txns("wise-cad")
	if err != nil || len(before) == 0 {
		t.Fatalf("setup stored %d rows, %v", len(before), err)
	}

	path, err := c.StartOver()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(c.cfg.DataDir, "backups", "finex-reset-20260102-030405.db"); path != want {
		t.Fatalf("StartOver path = %q, want %q", path, want)
	}
	if path != filepath.Join(c.BackupDir(), filepath.Base(path)) {
		t.Errorf("BackupDir() = %q does not hold %q", c.BackupDir(), path)
	}

	b, err := ledger.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if a, _ := b.Accounts(); len(a) != 1 {
		t.Errorf("backup holds %d accounts, want 1", len(a))
	}
	if cats, _ := b.Categories(); len(cats) != 1 || cats[0] != "Rent" {
		t.Errorf("backup categories = %q, want [Rent]", cats)
	}
	if rows, _ := b.Txns("wise-cad"); len(rows) != len(before) {
		t.Errorf("backup holds %d rows, want %d", len(rows), len(before))
	}

	if a, err := c.Accounts(); err != nil || len(a) != 0 {
		t.Errorf("Accounts() = %v, %v; want none", a, err)
	}
	if cats, err := c.Categories(); err != nil || len(cats) != 0 {
		t.Errorf("Categories() = %v, %v; want none", cats, err)
	}
	if w, err := c.Wallets(); err != nil || len(w) != 0 {
		t.Errorf("Wallets() = %v, %v; want none", w, err)
	}
	if f := c.PendingFiles(); len(f) != 0 {
		t.Errorf("PendingFiles() = %v, want none", f)
	}
	if _, err := c.SaveAccount(wiseForm()); err != nil {
		t.Errorf("adding an account after Start over: %v", err)
	}
}

func TestStartOverClearsPendingFilesAndExports(t *testing.T) {
	c := startOverCore(t)
	c.AddFiles([]string{wiseFile}) // pending: no account matches, so it isn't committed
	if len(c.PendingFiles()) == 0 {
		t.Fatal("setup left no pending file")
	}
	c.exports["wise-cad"] = &walletsExport{}
	if _, err := c.StartOver(); err != nil {
		t.Fatal(err)
	}
	if n := len(c.PendingFiles()); n != 0 || len(c.exports) != 0 {
		t.Errorf("after Start over: %d pending files, %d exports; want 0 and 0", n, len(c.exports))
	}
}

func TestStartOverBackupFails(t *testing.T) {
	c := startOverCore(t)
	if _, err := c.SaveAccount(wiseForm()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.BackupDir(), []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartOver(); err == nil {
		t.Fatal("StartOver succeeded although the backup folder is a file")
	}
	if a, err := c.Accounts(); err != nil || len(a) != 1 {
		t.Errorf("Accounts() = %v, %v; want the account kept", a, err)
	}
	if _, err := os.Stat(filepath.Join(c.cfg.DataDir, "finex.db")); err != nil {
		t.Errorf("finex.db is gone: %v", err)
	}
}

func TestStartOverKeepsDebugLog(t *testing.T) {
	c := startOverCore(t)
	if err := c.SetDebugLog(true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartOver(); err != nil {
		t.Fatal(err)
	}
	if !c.Boot().DebugLog {
		t.Error("Boot().DebugLog is off after Start over")
	}
	if v, _ := c.led.Setting(debugLogKey); v != "on" {
		t.Errorf("stored debug_log = %q, want on", v)
	}
}

func TestStartOverLeavesDebugLogOff(t *testing.T) {
	c := startOverCore(t)
	if _, err := c.StartOver(); err != nil {
		t.Fatal(err)
	}
	if v, _ := c.led.Setting(debugLogKey); v != "" || c.Boot().DebugLog {
		t.Errorf("debug_log = %q, DebugLog = %v; want off", v, c.Boot().DebugLog)
	}
}

func TestStartOverBeforeBoot(t *testing.T) {
	cfg := testConfig(t)
	c := New(func(string, any) {}, nil, nil, cfg)
	if _, err := c.StartOver(); err == nil || err.Error() != "The app hasn't started yet." {
		t.Errorf("StartOver before Boot = %v, want \"The app hasn't started yet.\"", err)
	}
}

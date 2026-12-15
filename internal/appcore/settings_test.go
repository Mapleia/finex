package appcore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/parsers"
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
	if err := c.led.AddCategories("Rent"); err != nil {
		t.Fatal(err)
	}
	ingestFixture(t, c, wiseFile)
	before, err := c.led.Txns("wise-cad")
	if err != nil || len(before) == 0 {
		t.Fatalf("setup stored %d rows, %v", len(before), err)
	}

	res, err := c.StartOver()
	if err != nil || res.Warning != "" {
		t.Fatalf("StartOver = %+v, %v", res, err)
	}
	path := res.Backup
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
	if n := len(restart(t, c).PendingFiles()); n != 0 {
		t.Errorf("after a restart: %d pending files, want 0", n)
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

func TestStartOverKeepsDebugLogSetting(t *testing.T) {
	for _, on := range []bool{true, false} {
		c := startOverCore(t)
		if err := c.SetDebugLog(on); err != nil {
			t.Fatal(err)
		}
		if _, err := c.StartOver(); err != nil {
			t.Fatal(err)
		}
		want := ""
		if on {
			want = "on"
		}
		if v, _ := c.led.Setting(debugLogKey); v != want || c.Boot().DebugLog != on {
			t.Errorf("debug log on=%v: stored %q, Boot().DebugLog = %v; want %q and %v", on, v, c.Boot().DebugLog, want, on)
		}
	}
}

func TestStartOverBeforeBoot(t *testing.T) {
	cfg := testConfig(t)
	c := newCore(func(string, any) {}, parsers.Registry(), cfg)
	if _, err := c.StartOver(); err == nil || err.Error() != "The app hasn't started yet." {
		t.Errorf("StartOver before Boot = %v, want \"The app hasn't started yet.\"", err)
	}
}

// TestStartOverSettingFailsWarns: the ledger is emptied but the debug-log
// setting can't be written back, so the backup path comes with a Warning.
func TestStartOverSettingFailsWarns(t *testing.T) {
	c := startOverCore(t)
	c.setSetting = func(*ledger.Ledger, string, string) error { return errors.New("sample failure") }
	res, err := c.StartOver()
	want := filepath.Join(c.BackupDir(), "finex-reset-20260102-030405.db")
	if err != nil || res.Backup != want || !strings.HasPrefix(res.Warning, "finex is empty, but the debug-log setting couldn't be restored: ") ||
		!strings.HasSuffix(res.Warning, ": Sample failure.") {
		t.Errorf("StartOver = %+v, %v; want the backup path and a warning", res, err)
	}
}

func TestExportFormatSetting(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	s, err := c.ExportSettings()
	if err != nil || s.Format != "spendee" || len(s.Formats) != 2 || s.Formats[1] != (FormatView{ID: "ynab", Name: "YNAB"}) {
		t.Fatalf("default ExportSettings = %+v, %v", s, err)
	}
	v, err := c.BuildExport("a")
	if err != nil || v.App != "Spendee" || !v.Categories {
		t.Fatalf("default BuildExport = %+v, %v", v, err)
	}
	if steps := strings.Join(v.Steps, "\n"); !strings.Contains(steps, `Pick the wallet "Wise a"`) || !strings.Contains(steps, "Include first row") || strings.Contains(steps, "{wallet}") {
		t.Errorf("Spendee steps = %q", v.Steps)
	}

	if err := c.SetExportFormat("ynab"); err != nil {
		t.Fatal(err)
	}
	if s, err := c.ExportSettings(); err != nil || s.Format != "ynab" {
		t.Errorf("after set, ExportSettings = %+v, %v", s, err)
	}
	v, err = c.BuildExport("a")
	if err != nil || v.App != "YNAB" || v.Categories || !strings.HasPrefix(string(c.exports["a"].file.CSV), "Date,Payee,") {
		t.Errorf("YNAB BuildExport = %+v, %v", v, err)
	}
	if steps := strings.Join(v.Steps, "\n"); strings.Contains(steps, "Include first row") || strings.Contains(steps, "Spendee") || strings.Contains(steps, "{wallet}") || !strings.Contains(steps, "Outflow → Outflow") {
		t.Errorf("YNAB steps = %q", v.Steps)
	}

	for _, id := range []string{"x", ""} {
		if err := c.SetExportFormat(id); err == nil {
			t.Errorf("SetExportFormat(%q): no error", id)
		}
	}
	if got, _ := c.led.Setting("export_format"); got != "ynab" {
		t.Errorf("stored format = %q after refused sets, want ynab", got)
	}

	if err := c.led.SetSetting("export_format", "x"); err != nil {
		t.Fatal(err)
	}
	// Settings must still list the formats, so the page can repair the value.
	if s, err := c.ExportSettings(); err != nil || s.Format != "x" || len(s.Formats) != 2 {
		t.Errorf("ExportSettings with stored x = %+v, %v; want Format x, both formats, no error", s, err)
	}
	if _, err := c.BuildExport("a"); err == nil || !strings.Contains(err.Error(), `"x"`) {
		t.Errorf("BuildExport with stored x: %v, want an error naming x", err)
	}
}

func TestBuildExportYNABUncategorized(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	ingestFixture(t, c, walletsFixture(walletsJan))
	if err := c.SetExportFormat("ynab"); err != nil {
		t.Fatal(err)
	}
	if v, err := c.BuildExport("a"); err != nil || v.Rows == 0 || len(v.NewCategories) != 0 {
		t.Errorf("YNAB BuildExport = %+v, %v", v, err)
	}
}

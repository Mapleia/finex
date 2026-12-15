//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"finex/internal/appcore"
)

// version is set by release builds: -ldflags "-X main.version=0.1.0".
var version = "dev"

// App is bound to the page as window.go.main.App. Each method is one call
// into internal/appcore.
type App struct {
	ctx  context.Context
	core *appcore.Core
	// dataDir is the folder main chose; the page shows it and opens it.
	dataDir string
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	runtime.OnFileDrop(ctx, func(_, _ int, paths []string) { a.core.AddFiles(paths) })
}

func (a *App) shutdown(context.Context) { a.core.Close() }

func (a *App) emit(name string, data any) { runtime.EventsEmit(a.ctx, name, data) }

// Boot opens the ledger and reports what the page must show first.
func (a *App) Boot() appcore.BootState { return a.core.Boot() }

// SetDebugLog turns the debug log on or off and remembers it.
func (a *App) SetDebugLog(on bool) error { return a.core.SetDebugLog(on) }

// SetHideCommitted sets whether committed files leave the Files list.
func (a *App) SetHideCommitted(on bool) error { return a.core.SetHideCommitted(on) }

// OpenLogs opens the debug log folder in Explorer.
func (a *App) OpenLogs() {
	d := a.core.Log.Dir()
	_ = os.MkdirAll(d, 0o755) // logs appear only after the first line
	_ = explorer(`"` + d + `"`)
}

// DataFolder is the folder holding finex.db, backups and logs.
func (a *App) DataFolder() string { return a.dataDir }

// OpenDataFolder opens the data folder in Explorer.
func (a *App) OpenDataFolder() { _ = explorer(`"` + a.dataDir + `"`) }

// explorer passes args verbatim: Go's quoting breaks Explorer's arguments
// with spaces. Windows paths cannot contain '"'. An error means it didn't start.
func explorer(args string) error {
	exe := "explorer.exe"
	if root := os.Getenv("SystemRoot"); root != "" {
		exe = filepath.Join(root, "explorer.exe")
	}
	cmd := exec.Command(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: "explorer.exe " + args}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // explorer exits 1 even on success
	return nil
}

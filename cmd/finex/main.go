//go:build windows

// Command finex is the Windows desktop app: a Wails window over
// internal/appcore.
package main

import (
	"embed"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"finex/internal/appcore"
	"finex/internal/debuglog"
	"finex/internal/parsers"
	"finex/internal/pdftext"
)

// The exe's icon and version info: rsrc_windows_amd64.syso holds icon.ico as
// icon group 3 (Wails' window icon, winc.AppIconID) and 32512 (IDI_APPLICATION,
// its window class icon); Explorer shows the first group, which is 3.
//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --out rsrc --arch amd64

// assets is only what the page loads. js/ is tsc's output: build it first
// (docs/building.md); without it the embed pattern fails the Go build.
// Wails serves from the folder that holds index.html.
//
//go:embed frontend/index.html frontend/*.css frontend/js
var assets embed.FS

func main() {
	root, err := chooseDataDir(registryDataDir)
	if err != nil {
		// The error names the folder. No reinstall advice: uninstalling deletes the ledger.
		fatalBox(err.Error() + "\n\nfinex keeps your ledger in its data folder. Check that the drive is connected, or restore the folder, then start finex again.")
		os.Exit(1)
	}
	log := debuglog.New(filepath.Join(root, "logs"), false) // Boot applies the stored setting
	cfg := appcore.Config{DataDir: root, Header: []string{"finex " + version + " on " + windowsVersion()}}
	if exe, err := pdftext.Find(os.Getenv, exeDir()); err != nil {
		// The log is still off, so note it in the header (written when logging turns on).
		cfg.Header = append(cfg.Header, "pdftotext: not found")
	} else {
		cfg.PDF = pdftext.Extract(exe)
	}
	app := &App{dataDir: root}
	app.core = appcore.New(app.emit, log, parsers.Registry(), cfg)
	err = wails.Run(&options.App{
		Title:            "finex",
		Width:            1200,
		Height:           760,
		MinWidth:         900,
		MinHeight:        560,
		BackgroundColour: windowGround(windowsDark()),
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true},
		Windows:          &windows.Options{WebviewUserDataPath: filepath.Join(root, "webview")},
	})
	if err != nil {
		log.Printf("window: %v", err)
		os.Exit(1)
	}
}

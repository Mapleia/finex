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

// assets is only what the page loads. js/ is tsc's output: build it first
// (docs/building.md); without it the embed pattern fails the Go build.
// Wails serves from the folder that holds index.html.
//
//go:embed frontend/index.html frontend/*.css frontend/js
var assets embed.FS

func main() {
	root := dataRoot()
	log := debuglog.New(filepath.Join(root, "logs"), false) // Boot applies the stored setting
	cfg := appcore.Config{DataDir: root, Header: []string{"finex " + version + " on " + windowsVersion()}}
	if exe, err := pdftext.Find(os.Getenv, exeDir()); err != nil {
		// The log is still off, so note it in the header (written when logging turns on).
		cfg.Header = append(cfg.Header, "pdftotext: not found")
	} else {
		cfg.PDF = pdftext.Extract(exe)
	}
	app := &App{}
	app.core = appcore.New(app.emit, log, parsers.Registry(), cfg)
	err := wails.Run(&options.App{
		Title:       "finex",
		Width:       1200,
		Height:      760,
		MinWidth:    900,
		MinHeight:   560,
		AssetServer: &assetserver.Options{Assets: assets},
		OnStartup:   app.startup,
		OnShutdown:  app.shutdown,
		Bind:        []any{app},
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true},
		Windows:     &windows.Options{WebviewUserDataPath: filepath.Join(root, "webview")},
	})
	if err != nil {
		log.Printf("window: %v", err)
		os.Exit(1)
	}
}

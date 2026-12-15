//go:build windows

package main

import (
	"slices"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"finex/internal/appcore"
)

// PickFiles lets the user choose statement files and adds them to the list.
func (a *App) PickFiles() []appcore.FileView {
	exts := append(slices.Clone(appcore.StatementExts), ".zip")
	paths, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "Add statements",
		Filters: []runtime.FileFilter{{DisplayName: "Statements (*" + strings.Join(exts, ", *") + ")", Pattern: "*" + strings.Join(exts, ";*")}},
	})
	if err != nil || len(paths) == 0 {
		return []appcore.FileView{}
	}
	return a.core.AddFiles(paths)
}

// EditFile applies account picks and periods to a file in the list.
func (a *App) EditFile(sha string, edits []appcore.StatementEdit) (appcore.FileView, error) {
	return a.core.EditFile(sha, edits)
}

// CommitFile stores a file in the ledger.
func (a *App) CommitFile(sha string) (appcore.FileView, error) { return a.core.CommitFile(sha) }

// DiscardFile removes a file from the list.
func (a *App) DiscardFile(id string) error { return a.core.DiscardFile(id) }

// RetryFile reads a failed file again and prepares it in its place.
func (a *App) RetryFile(id string) (appcore.FileView, error) { return a.core.RetryFile(id) }

// PendingFiles returns the files list.
func (a *App) PendingFiles() []appcore.FileView { return a.core.PendingFiles() }

// OpenListed opens the file of an entry in the files list.
func (a *App) OpenListed(id string) error { return open(a.core.ListedTarget(id)) }

// OpenStored opens the ingested file with that SHA.
func (a *App) OpenStored(sha string) error { return open(a.core.StoredTarget(sha)) }

// open shows t in the user's own viewer, or a zip selected in Explorer.
func open(t appcore.OpenTarget, err error) error {
	switch {
	case err != nil:
		return err
	case t.Select:
		explorer(`/select,"` + t.Path + `"`)
	default:
		explorer(`"` + t.Path + `"`)
	}
	return nil
}

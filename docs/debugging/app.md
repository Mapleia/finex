# App

## Dropping a file on the window does nothing

*Where:* `cmd/finex/frontend/src/app.ts`, `cmd/finex/app.go` · *Updated:* 2026-11-27

**Symptom:** dragging a statement over the window shows a "Copy" cursor, but dropping it adds no card.
**Cause:** in Wails v2.17.0, the window's `dragover`/`drop` listeners, which send dropped paths to Go, are installed only by the page-side `runtime.OnFileDrop` (`internal/frontend/runtime/desktop/draganddrop.js`). The Go-side `runtime.OnFileDrop` only subscribes to the `wails:file-drop` event, so it never fires without the page call.
**Fix:** `app.ts` calls `window.runtime.OnFileDrop(() => {}, true)` after mounting the screens. The paths still go to the Go handler in `app.go`, and `true` keeps the drop zone highlight. No automated test covers it, because the page tests use a fake runtime; check it by hand in the built app.
**If it comes back:** check that `DragAndDrop.EnableFileDrop` is set in `main.go` and the page call still runs. After a Wails upgrade, re-read `draganddrop.js`.

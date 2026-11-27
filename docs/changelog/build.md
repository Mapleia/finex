# Build and dependencies

## Allowed dependencies

*Where:* `go.mod` · *Updated:* 2026-11-26

The project uses only:

- the Go standard library and `golang.org/x/*`
- `modernc.org/sqlite`, the pure-Go SQLite driver
- `github.com/wailsapp/wails/v2`, the desktop window
- xpdf `pdftotext` 4.06, an external program

Adding anything else needs the user's approval first. Versions are pinned in `go.sum`, and `go mod verify` must pass. Excel files are read with `archive/zip` and `encoding/xml`.

**Why:** the app handles financial statements, so every dependency is a security risk. The user asked for well-known, high-visibility packages only. These are the same ones the user's vid-to-gif app already ships, and none of them needs a C compiler.

## PDF text comes from xpdf `pdftotext` 4.06

*Where:* `internal/pdftext` · *Updated:* 2026-11-26

PDFs are turned into text by xpdf's `pdftotext` 4.06. It is run as `pdftotext -enc UTF-8 -eol unix <mode> file.pdf -`, where the mode is `-raw` for most statements and `-table` for Amex PDF. The exe is bundled with the app and pinned by sha256. It is found through `FINEX_PDFTOTEXT`, then `bin\pdftotext.exe` next to the app, then `PATH`.

**Why:** every PDF layout was verified against this tool's output during design, so its exact text is what the parsers expect. Poppler's `pdftotext` lays out text differently. xpdf is a single exe with no DLLs, which keeps bundling simple. Its `-table` mode keeps each Amex PDF row on one line, so the Amex parser doesn't need text positions.

## Line endings are normalized to LF, except test fixtures

*Where:* `.gitattributes` · *Updated:* 2026-11-26

`.gitattributes` sets `* text=auto eol=lf`, so files are stored and checked out with LF on Windows, whatever `core.autocrlf` says. Files under any `testdata/` folder are marked `-text` and are never converted.

**Why:** Without it, Windows autocrlf rewrites line endings and makes diffs noisy. Fixtures must stay byte-exact because parsers are tested against the exact text of a statement, and a changed line ending could change what a test proves.

## Wails v2.17.0, built without the CLI

*Where:* `go.mod`, `cmd/finex` · *Updated:* 2026-11-27

The window is `github.com/wailsapp/wails/v2` v2.17.0, the version vid-to-gif ships. The app is built with plain `go build -tags desktop,production -ldflags "-H windowsgui"` (full command in `docs/building.md`); the `wails` CLI isn't installed or used.

**Why:** the page is plain HTML, CSS and JS with no build step, so the CLI would add a tool and nothing else. One version across both apps means one set of Wails behaviour to know.

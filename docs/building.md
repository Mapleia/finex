# Building

## The app

Needs only Go. The `wails` CLI isn't used:

```powershell
go build -trimpath -tags desktop,production -ldflags "-H windowsgui -s -w" -o dist/finex.exe ./cmd/finex
```

The page inside the app is plain JavaScript in `cmd/finex/frontend/`. Its tests need Node.js 22 or newer:

```
node --test "cmd/finex/frontend/*.test.js"
```

On a dev machine, point `FINEX_PDFTOTEXT` at a `pdftotext.exe` (xpdf 4.06) before starting the app. Without it, and with no `bin\pdftotext.exe` next to the exe or on `PATH`, the app runs but can't read PDF statements.

The app keeps its data in `%LOCALAPPDATA%\finex\`: `finex.db`, `backups\`, `logs\` and `webview\`.

Packaging (the installer and the bundled `pdftotext`) is plan 6.

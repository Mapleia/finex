# Building

## The app

Needs Go and Node.js 24 or newer. The `wails` CLI isn't used. The page is TypeScript in `cmd/finex/frontend/src/`; compile it to `cmd/finex/frontend/js/` first, because the Go build embeds `js/` and fails without it:

```powershell
cd cmd/finex/frontend
npm ci
npm run build
cd ../../..
go build -trimpath -tags desktop,production -ldflags "-H windowsgui -s -w" -o dist/finex.exe ./cmd/finex
```

`go vet ./...` and `go test ./...` compile `cmd/finex` too, so they also need `js/`.

The exe's icon comes from the committed `cmd/finex/rsrc_windows_amd64.syso`. After changing `icon.svg` or `icon-small.svg`, re-render the PNGs and the .ico, then run `go generate ./cmd/finex`:

```powershell
go generate ./cmd/finex
```

`go generate` runs go-winres v0.3.3 on `winres.json` (icon and version info) through `go run`, which downloads the tool on first use.

## Tests

```powershell
cd cmd/finex/frontend
npm test
npm run check
cd ../../..
go test ./...
```

`npm test` runs the page's `*.test.ts` files with `node --test`; Node strips the types, so there is no compile step. `npm run check` type-checks the page without writing `js/`. `models.d.ts` is generated from the Go types: after changing a type the page uses, run `go test ./internal/appcore -run TestTSModels -update`.

On a dev machine, point `FINEX_PDFTOTEXT` at a `pdftotext.exe` (xpdf 4.06) before starting the app. Without it, and with no `bin\pdftotext.exe` next to the exe or on `PATH`, the app runs but can't read PDF statements.

The app keeps its data in `%LOCALAPPDATA%\finex\`: `finex.db`, `backups\`, `logs\` and `webview\`.

## Releasing

One-time setup: WiX 6.0.2 (`dotnet tool install --global wix --version 6.0.2`, then `wix extension add --global WixToolset.UI.wixext/6.0.2`), `gh` logged in, and the release commit pushed to `origin`. Then run `.\release.ps1` and give an `a.b.c` tag such as `v0.1.0`. The script fetches the pinned `pdftotext` into `bin\` (about 20 MB the first time, checked against `deps.json`), builds the page and the exe with the version, builds `dist\finex-<version>.msi`, writes `dist\checksums.txt`, and after a `y` runs `gh release create`, which tags the pushed HEAD. Nothing is published until that `y`, so check `dist\` first. The installer layout is in `installer\finex.wxs`.

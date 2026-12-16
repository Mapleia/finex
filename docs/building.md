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

If you move from a local build to the installed app, close finex, then copy `finex.db` (and `finex.db-wal` if it exists) from `%LOCALAPPDATA%\finex` into the data folder you chose at install before starting the installed finex. A local build uses `%LOCALAPPDATA%\finex` only while nothing is installed.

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

A local build (no `HKCU\Software\finex\DataDir`) keeps its data in `%LOCALAPPDATA%\finex\`: `finex.db`, `backups\`, `logs\` and `webview\`. The installed app keeps them in the folder chosen at install.

## CI

`.github/workflows/ci.yml` runs on pushes to `main` and on pull requests: the page build and tests, `go vet`, and `go test -json -cover ./...`. `go run ./build/testsummary gotest.json` turns the JSON into a per-package summary (counts, time, coverage, failed-test output) on the run page and an error annotation per failed test; it exits non-zero on any failure or when no tests ran. To see it locally:

```powershell
go test -json -cover -count=1 ./... > gotest.json
go run ./build/testsummary gotest.json
```

The release workflow calls `ci.yml` first.

## Release

A pushed `vA.B.C` tag builds a draft release (`.github/workflows/release.yml`):

1. Write what's new for users in `docs/releases/vA.B.C.md`, by feature, then push `main`. The workflow stops without this file; GitHub's changelog link is added below it.
2. `git tag v0.1.0 && git push origin v0.1.0`
3. Wait for the workflow (Actions tab). It tests, builds the exe and the MSI, and creates a draft release with `finex.exe`, `finex-<version>.msi` and `checksums.txt`.
4. Download the MSI from the draft release and install it.
5. Publish the draft on GitHub.

To build the MSI locally without a release, install WiX once (`dotnet tool install --global wix --version 6.0.2`, then `wix extension add --global WixToolset.UI.wixext/6.0.2 WixToolset.Util.wixext/6.0.2`), then from the repo root, with the page built as in "The app":

```powershell
go run ./build/fetchtools deps.json bin
go build -trimpath -tags desktop,production -ldflags "-H windowsgui -s -w -X main.version=0.1.0" -o dist\finex.exe ./cmd/finex
wix build installer\finex.wxs -ext WixToolset.UI.wixext -ext WixToolset.Util.wixext -arch x64 -pdbtype none -d Version=0.1.0 -d AppExe=dist\finex.exe -d AppIcon=cmd\finex\icon.ico -d ToolsDir=bin -o dist\finex-0.1.0.msi
```

The first `fetchtools` run downloads xpdf (about 20 MB, checked against `deps.json`). The installer layout is in `installer\finex.wxs`.

`installer\test.ps1` installs, upgrades and uninstalls the MSI for real and checks what each step leaves behind. CI runs it (`.github/workflows/installer.yml`) only when a push to `main` or a pull request changes `installer/**` or that workflow, or by hand from the Actions tab. Run it locally only on a throwaway machine (Windows Sandbox): it installs and uninstalls finex.

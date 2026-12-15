# Contributing to finex

finex is a Go desktop app ([Wails](https://wails.io/) v2, SQLite) with a TypeScript page.

## Requirements

To build finex you need:

- Windows
- [Go](https://go.dev/dl/) 1.26 or newer
- [Node.js](https://nodejs.org/) 24 or newer, to compile and test the page
- xpdf `pdftotext` 4.06, from [xpdfreader.com](https://www.xpdfreader.com/download.html), for PDF statements

finex looks for `pdftotext` in this order:

1. the path in the `FINEX_PDFTOTEXT` environment variable
2. `bin\pdftotext.exe` next to the app
3. your `PATH`

### Build

```powershell
cd cmd/finex/frontend
npm ci
npm run build
cd ../../..
go build -trimpath -tags desktop,production -ldflags "-H windowsgui -s -w" -o dist/finex.exe ./cmd/finex
```

`npm run build` compiles the page's TypeScript into `cmd/finex/frontend/js/`, which the Go build embeds. See [docs/building.md](docs/building.md).

## Tests

```powershell
cd cmd/finex/frontend
npm test
cd ../../..
go test ./...
```

Run `npm run build` at least once before `go test ./...`, because the Go tests also compile the app, which embeds the compiled page.

## Testing against your own statements

Some tests read your real statements, to catch layouts the made-up fixtures don't cover. They are skipped unless `FINEX_PRIVATE_SAMPLES` points at a folder of statements.

1. Make a folder **outside the repo**, with one subfolder per parser package:

   ```
   D:\statements\
     rbcvisa\       RBC Visa PDFs (*.pdf)
     rbcqbo\        RBC chequing downloads (*.qbo)
     rbcchequing\   RBC chequing PDFs (*.pdf)
     rbcsavings\    RBC savings PDFs (*.pdf), read by the rbcchequing parser
     wise\          Wise balance statement CSVs (*.csv)
     simplii\       Simplii chequing and savings PDFs (*.pdf)
     simpliivisa\   Simplii Visa PDFs (*.pdf)
     amexpdf\       American Express PDFs (*.pdf)
     wscash\        Wealthsimple Cash PDFs (*.pdf)
     wsactivities\  Wealthsimple activities exports (*.csv)
   ```

   Each new parser package reads its own subfolder, named after the package under `internal/parsers/`.

2. Set the variable once for your user account, then open a new terminal:

   ```powershell
   [Environment]::SetEnvironmentVariable("FINEX_PRIVATE_SAMPLES", "D:\statements", "User")
   ```

   For one session only, use `$env:FINEX_PRIVATE_SAMPLES = "D:\statements"`.

3. PDF tests also need `pdftotext` (see Requirements). Set `FINEX_PDFTOTEXT` if it isn't next to the app or on your `PATH`.

4. Run `go test ./internal/parsers/...`. Each parser checks that every sample parses and adds up against its printed balances; RBC Visa and RBC chequing PDFs also check that each statement continues the previous one. Wealthsimple activities prints no balances, so it only checks that each file parses. A missing or empty subfolder is skipped.

These tests print file names only, never amounts, names, descriptions or account numbers. Real statements never go in the repo; fixtures, tests and docs use made-up values.

## Adding a bank

A bank or format is one parser package under `internal/parsers/` plus one line in `internal/parsers/parsers.go`. The contract is the `Parser` type in `internal/statement`. Nothing else in the app names a bank.

## Adding a budgeting app

An import format is one `Format` value in its own file under `internal/export/`, plus its entry in `Formats` in `internal/export/format.go`. It holds the app's name, whether the app imports categories, the steps to follow on the app's import screen, and the function that writes the CSV. `ynab.go` is a short example. Settings lists every format in `Formats`, so the page needs no change.

In the pull request, link the app's own documentation of its import file.

## Dependencies

finex keeps its dependencies to a short, approved list, because it handles financial statements. Open an issue before proposing a new one. The list and the reasons are in [docs/changelog/build.md](docs/changelog/build.md).

## Docs

- [Architecture](docs/architecture.md): layout, import rules and diagrams
- [Building](docs/building.md): build details, CI and releases
- [Changelog](docs/changelog/README.md): the current state of each area, and why
- [Debugging](docs/debugging/README.md): diagnosed problems by area

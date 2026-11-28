# finex

Turns bank statements into Spendee import files. Drop in the statements you download from your banks. finex reads them, checks each one adds up against the bank's own balances, and writes one Spendee CSV per wallet. Every wallet then matches the bank to the cent, with no hand entry to drift.

Everything runs on your machine. finex never touches the network, and it never talks to Spendee.

## Status

Early. Plan 1, the core engine, is done and tested: money, parsers, the ledger, ingest, reconciliation and the Spendee export.

The desktop app is plan 2 and is in progress. There is no window to run yet, so for now you work with the Go packages and their tests.

Supported formats today:

- RBC Visa statements (PDF)
- Wise balance statements (CSV)

Later plans add more banks, transfer pairing between your own wallets, a backfill guide for missing statements, and the installer.

## Requirements

- Windows
- [Go](https://go.dev/dl/) 1.26 or newer
- [Node.js](https://nodejs.org/) 24 or newer, to compile and test the page
- xpdf `pdftotext` 4.06, from [xpdfreader.com](https://www.xpdfreader.com/download.html), for PDF statements

finex looks for `pdftotext` in this order:

1. the path in the `FINEX_PDFTOTEXT` environment variable
2. `bin\pdftotext.exe` next to the app
3. your `PATH`

## Building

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

Some tests read real statements and are skipped unless you opt in. Put your own statements in a folder outside the repo, one subfolder per parser (`rbcvisa`, `wise`), and point `FINEX_PRIVATE_SAMPLES` at it:

```powershell
$env:FINEX_PRIVATE_SAMPLES = "D:\statements"
go test ./...
```

Real statements never go in the repo. Tests and docs use made-up values only, and the private-sample tests print file names, never amounts.

## Privacy

No network access at runtime. Your data stays in `%LOCALAPPDATA%\finex`. The only internet involved is you downloading your own statements.

## Adding a bank

A bank or format is one parser package under `internal/parsers/` plus one line in `internal/parsers/parsers.go`. The contract is the `Parser` type in `internal/statement`. Nothing else in the app names a bank.

## Docs

- [Design spec](docs/superpowers/specs/2026-11-26-spendee-consolidator-design.md): what finex does and why
- [Architecture](docs/architecture.md): layout, import rules and diagrams
- [Plans](docs/superpowers/plans/): the build plans, one per stage
- [Changelog](docs/changelog/README.md): the current state of each area, and why
- [Debugging](docs/debugging/README.md): diagnosed problems by area
- [CLAUDE.md](CLAUDE.md): working rules for agent sessions

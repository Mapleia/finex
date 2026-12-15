# finex

Turns bank statements into Spendee import files. Drop in the statements you download from your banks. finex reads them, checks each one adds up against the bank's own balances, and writes one Spendee CSV per wallet. Every wallet then matches the bank to the cent, with no hand entry to drift.

Everything runs on your machine. finex never touches the network, and it never talks to Spendee.

## Status

Plans 1–4 are done: the core engine (money, parsers, the ledger, ingest, reconciliation, the Spendee export), the desktop app, the parsers for every bank listed below, and transfer pairing between your own wallets, including mirrored wallets that have no statements. Settings has the debug-log switch and Start over, which saves a backup copy and then empties finex. Build it as below and run `dist\finex.exe`; its data is in `%LOCALAPPDATA%\finex`.

Supported formats today:

- RBC Visa statements (PDF)
- RBC chequing downloads (QBO)
- Wise balance statements (CSV)
- Simplii chequing and savings statements (PDF)
- Simplii Visa statements (PDF)
- American Express card statements (PDF)
- Wealthsimple Cash monthly statements (PDF)
- Wealthsimple activities exports (CSV), for the TFSA and RRSP wallets

A `.zip` of these statements is accepted too: finex opens it in memory and adds each file in it, up to 500 files and 200 MB unpacked.

Later plans add more banks and a backfill guide for missing statements.

## Install

Download the MSI from the [Releases](https://github.com/Mapleia/finex/releases) page and run it. It includes `pdftotext`, so PDF statements work out of the box.

The MSI is not code-signed, so Windows SmartScreen says "Windows protected your PC" with an "unknown publisher". Choose "More info", then "Run anyway".

The installer is per user: no administrator prompt, and the Start-menu shortcut is yours alone. It asks for two folders: where to install finex (default `%LOCALAPPDATA%\Programs\finex`) and where to keep its data, the ledger, backups and logs (default a `data` folder inside the install folder). Both are fixed once chosen: an upgrade reuses them without asking, and there is no setting to move them later. **Uninstalling deletes finex's ledger, backups, logs and WebView data in the data folder**, and the folder itself if it is then empty, so export to Spendee first. Other files you keep there stay. Installing a new version keeps it all.

If you have a ledger from a local build, close finex, then copy `finex.db` (and `finex.db-wal` if it exists) from `%LOCALAPPDATA%\finex` into the new data folder before starting the installed finex.

## Building from source

To build from source you need:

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

3. PDF tests also need `pdftotext` (see Building from source). Set `FINEX_PDFTOTEXT` if it isn't next to the app or on your `PATH`.

4. Run `go test ./internal/parsers/...`. Each parser checks that every sample parses and adds up against its printed balances; RBC Visa also checks that each statement continues the previous one. Wealthsimple activities prints no balances, so it only checks that each file parses. A missing or empty subfolder is skipped.

These tests print file names only, never amounts, names, descriptions or account numbers. Real statements never go in the repo; fixtures, tests and docs use made-up values.

## Privacy

No network access at runtime. Your data stays in the data folder you chose at install (`%LOCALAPPDATA%\finex` for a local build). The only internet involved is you downloading your own statements.

## Adding a bank

A bank or format is one parser package under `internal/parsers/` plus one line in `internal/parsers/parsers.go`. The contract is the `Parser` type in `internal/statement`. Nothing else in the app names a bank.

## Docs

- [Design spec](docs/superpowers/specs/2026-11-26-spendee-consolidator-design.md): what finex does and why
- [Architecture](docs/architecture.md): layout, import rules and diagrams
- [Plans](docs/superpowers/plans/): the build plans, one per stage
- [Changelog](docs/changelog/README.md): the current state of each area, and why
- [Debugging](docs/debugging/README.md): diagnosed problems by area
- [CLAUDE.md](CLAUDE.md): working rules for agent sessions

## Licence

Copyright (C) 2026 Mapleia. finex is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. See [LICENSE](LICENSE). The third-party components in the installer, including the GPL-licensed xpdf `pdftotext`, and their licences are in [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt).

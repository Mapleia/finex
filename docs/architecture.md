# Architecture

How finex is put together. The design (what it does and why) is in `docs/superpowers/specs/2026-11-26-spendee-consolidator-design.md`. The reasoning behind each choice here is recorded in `docs/changelog/architecture.md`.

## Repository layout

One Go module, `finex`. It follows go.dev/doc/modules/layout's server-project shape: commands under `cmd/`, everything else under `internal/`, and no `pkg/`.

```
go.mod
deps.json                  pins the external tool (xpdf pdftotext): URL, zip entry, sha256
.github/workflows/ci.yml        tests on pushes to main and pull requests; release.yml calls it
.github/workflows/release.yml   a pushed vA.B.C tag runs ci.yml, then builds the exe and MSI and drafts a release
LICENSE                    GPL-3.0 text; THIRD-PARTY-NOTICES.txt lists what ships with it
cmd/finex/                 desktop app: Wails main, bound App struct, paths
  frontend/                the page: index.html and CSS here; tsc turns src/ into js/
    src/                   TypeScript modules and their *.test.ts
      models.d.ts          generated from appcore's types by internal/appcore/tsmodels_test.go
      api.d.ts             the bound App methods and runtime functions, by hand
      dev/                 contrast check and its test; tsc skips it, so js/ never holds it
    js/                    tsc output (generated, ignored); the app embeds it
build/testsummary/         CI: turns `go test -json -cover` output into the run summary and annotations (stdlib)
build/fetchtools/          release-time: fetches the pinned pdftotext into bin/ (stdlib; tests use a local TLS server)
installer/                 finex.wxs (WiX 6 MSI) and license.rtf (the licence dialog's notice)
third_party/xpdf/          xpdf's README, COPYING, COPYING3 and pdftotext help, shipped beside pdftotext.exe
bin/  dist/                generated and git-ignored: the fetched pdftotext; the release's exe, MSI and checksums
internal/
  money/                   integer minor units, parse/format per currency
  statement/               domain types (Statement, Txn, Kind, Proof) + Parser contract + Registry
  parsers/                 parsers.Registry(): the one explicit list of supported formats
    rbcvisa/  wise/  ...   one package per (institution, format); testdata/ beside each
    parsertest/            test helpers shared by the parser packages' tests (_test.go imports only)
  pdftext/                 runs the bundled pdftotext
  proc/                    hides child console windows (copied from vid-to-gif)
  debuglog/                the opt-in debug log; writes only values marked Safe
  ledger/                  SQLite: accounts, categories, files, statements, txns, rules, settings, batches, backfill marks; migrations; backups
    ledgertest/            test-only helpers for packages above ledger (temp ledger, row storing, Wise fixture ingest)
  reconcile/               balance proofs and chains (pure functions)
  ingest/                  file → preview (detect, parse, match account, reconcile) → commit
  pairing/                 transfer pairing and mirror rules
  categorize/              rules, rule suggestions and redundancy, and the match search behind the panel
  backfill/                the backfill guide: next statement to fetch, missing periods
  export/                  picks rows, guards, starting amount, batches; import formats (one file each: spendee.go, ynab.go) and the spreadsheet export (sheet.go)
  appcore/                 everything the page calls, and unpacking dropped .zip files; no Wails import
  repocheck/               tests only: fail on a form feed in a tracked text file or a backslash-f escape in Go and TypeScript source (no code, imports nothing)
docs/
  architecture.md          this file
  changelog/  debugging/   per-area notes (see their READMEs)
  superpowers/             specs and plans
```

## Layers and import direction

Imports only point downward in this list. A package never imports one above it. The test-helper packages (`ledgertest`, `parsertest`), imported only from `_test.go` files, may import any package their tests need, because tests sit above every layer.

1. `cmd/finex`: Wails glue only. Each bound method is one call into `appcore`.
2. `appcore`: the page's API. It holds no business rules, only orchestration, events and turning errors into plain sentences.
3. `ingest`, `export`, `pairing`, `categorize`, `backfill`: the operations.
4. `ledger`: the only package that talks to SQLite.
5. `reconcile`: pure checks over `statement` values.
6. `parsers` and `parsers/*`: turn file bytes into `statement` values. They never touch the ledger.
7. `statement`, `money`, `pdftext`, `proc`, `debuglog`: the foundations.

Only the packages under `internal/parsers/` name an institution. Everything else works from a parser's declared kind and proof level.

```mermaid
flowchart TD
    classDef planned stroke-dasharray: 5 5

    subgraph L1["1. app"]
        cmd["cmd/finex"]
    end
    subgraph L2["2. page API"]
        appcore
    end
    subgraph L3["3. operations"]
        ingest
        export
        pairing
        categorize
        backfill
    end
    subgraph L4["4. storage"]
        ledger
    end
    subgraph L5["5. checks"]
        reconcile
    end
    subgraph L6["6. formats"]
        parsers
        rbcvisa["parsers/rbcvisa"]
        rbcqbo["parsers/rbcqbo"]
        rbcchequing["parsers/rbcchequing"]
        wise["parsers/wise"]
        simplii["parsers/simplii"]
        simpliivisa["parsers/simpliivisa"]
        amexpdf["parsers/amexpdf"]
        wscash["parsers/wscash"]
        wsactivities["parsers/wsactivities"]
    end
    subgraph L7["7. foundations"]
        statement
        money
        pdftext
        proc
        debuglog
    end

    cmd --> appcore & pdftext & debuglog
    cmd -->|"builds the Registry"| parsers
    appcore --> ingest & export & categorize & ledger & debuglog
    appcore --> pairing & backfill
    pairing --> ledger & statement
    categorize --> ledger
    backfill --> ledger
    ingest --> ledger & reconcile & statement
    export --> ledger & reconcile
    ledger --> statement
    reconcile --> statement
    parsers --> rbcvisa & rbcqbo & rbcchequing & wise & simplii & simpliivisa & amexpdf & wscash & wsactivities & statement
    rbcvisa & rbcqbo & rbcchequing & wise & simplii & simpliivisa & amexpdf & wscash & wsactivities --> statement
    pdftext --> proc
```

Solid arrows are imports that exist today, checked with `go list`. Dashed arrows and boxes are planned, and their arrows follow the rule above. Nearly everything also imports `money` and `statement`; those arrows are left out. `ingest` doesn't import `parsers`: `cmd/finex` builds the `statement.Registry` and `appcore` passes it on. `cmd/finex` finds `pdftotext` with `pdftext` and hands `appcore` the extract function, so `appcore` reads PDFs without importing `pdftext`.

## Data flow

```mermaid
flowchart TD
    classDef planned stroke-dasharray: 5 5

    folder[/"new file in the statement folder"/] -->|"looked at every 5 s"| unzip
    drop[/"file or zip dropped on the page"/] --> unzip["appcore<br/>a zip is unpacked in memory into its entries"]
    unzip --> prepare["ingest.Prepare<br/>detect parser, parse, match account, reconcile"]
    prepare --> preview["Preview<br/>detected parser, matched account, problems"]
    preview --> pick{{"you pick the account and period"}}
    pick --> commit["ingest.Commit<br/>one SQL transaction"]
    preview -->|"from the folder, and ingest.Hold finds nothing to ask"| commit
    commit --> ledger[("ledger<br/>finex.db")]

    ledger --> cat["categorize<br/>category, labels"]
    ledger --> pair["pairing<br/>Auto: pair by shared id (Wise), by amount, to a mirrored wallet"]
    pair -->|"ambiguous rows, mirror offers"| ask{{"you answer on the Transfers tab"}}
    ask --> pair
    cat --> ledger
    pair --> ledger

    ledger --> build["export.Build<br/>guards, starting amount"]
    build --> csv[/"import file<br/>Spendee or YNAB, as chosen in Settings"/]
    csv -->|"rows held until confirmed"| ledger
    csv --> imp{{"you import it into the app"}}
    imp --> confirm["appcore.ConfirmExport"]
    confirm -->|"1. backup"| bak[/"backups/finex-timestamp.db"/]
    confirm -->|"2. export.Confirm marks the rows"| ledger
```

Pairing may give `Transfer` to a row that is uncategorized, already `Transfer`, or categorized by a rule (`txns.rule_id` set); a category set by hand stays. The rules and pairing run together (`appcore`'s `pairAll`: the rules, pairing, then the rules again) over every open row in the ledger after each change that can move a category or create a candidate: a file commit, a categorize, a saved or removed rule, an added category, each answer on the Transfers tab (confirm, send to a mirrored wallet, none of these), an unpair, a removed pair rule, an account edit that changes its currency or kind, a removed account, a removed statement file, a category edit, a row edit on the wallet screen, saving or confirming an export, and resetting the export history. The rules apply the most specific matching rule (`ledger.Rules()` order) to uncategorized and rule-set rows that aren't exported, held or `Transfer`, so a rule-set row follows the rules as they change; rows set by hand stay. It all runs in the same SQL transaction as the change, so if it fails the change is rolled back too. The Transfers tab shows the questions and offers it can't decide. `appcore` gives pairing the parser IDs whose `SharedIDs` is set, the only formats it pairs by id. Saving an export holds its rows (`ledger.Hold`) until it is confirmed or rebuilt, and pairing treats a held row as exported. A file that is a `.zip` is opened in memory and each file in it is read as if it had been dropped.

**Statement folder:** while the app runs, `appcore.lookFolder` looks at the chosen folder every 5 seconds and only ever reads in it. It parses new files outside the lock, then under it stores the list and the files' SHAs in one transaction and commits each new file that `ingest.Hold` lets through, with the write `CommitFile` uses. Everything else waits in the files list: files that were there when the folder was chosen, files a rule holds back, and any file after an error. A look is dropped when the folder changed, Start over ran or the app is closing before it lists anything. When a listed file is still being read, the look lists nothing and keeps what it parsed for the next one.

`Prepare` reads the ledger but writes nothing. `Confirm` records one batch and tags each exported transaction with it, so the same row can't be exported twice. `appcore` picks the format (`export.FormatByID` on the stored `export_format` setting) and passes it to `Build`. `appcore.SaveSheet` writes every row of every wallet through `export.Sheet` without touching batches or holds, and `appcore.ResetExports` forgets all batches and holds after a backup, then runs `pairAll` in the same transaction.

## State

Everything lives in one SQLite file, `finex.db`, in the data folder: the installer's `HKCU\Software\finex\DataDir`, or `%LOCALAPPDATA%\finex` when none is recorded. That covers the wallets added on the Wallets screen, the category list, every ingested file (by sha256), statements, transactions, rules, transfer pairs, pair rules and mirror refusals, settings (the debug-log switch, the export format, the statement folder and its switch), export batches, the backfill guide's marks, the files screen's list, and the statement folder's state. No JSON config file exists. Next to the database, the data folder holds `backups\`, `logs\` (debug log, off by default) and `webview\`.

```mermaid
erDiagram
    accounts ||--o{ statements : "account_id"
    accounts ||--o{ txns : "account_id"
    accounts ||--o{ batches : "account_id"
    files ||--o{ statements : "file_sha"
    statements ||--o{ txns : "statement_id"
    batches |o--o{ txns : "batch_id, NULL until exported"
    txns ||--o{ pairs : "out_id, in_id"
    accounts ||--o{ pair_rules : "account_id, other_account_id"
    txns ||--o{ mirror_refusals : "txn_id"
    accounts ||--o{ mirror_refusals : "account_id"
    categories {
        int position PK
        text name
    }
    pairs {
        int id PK
        int out_id FK "a row is in one live pair, as out_id or in_id"
        int in_id FK
        text how "id, amount, user or mirror"
        int refused "1 once unpaired"
    }
    pair_rules {
        int id PK
        text account_id FK
        text other_account_id FK
        text mode "contains or exact"
        text pattern
    }
    mirror_refusals {
        int txn_id PK, FK
        text account_id PK, FK
    }
    files {
        text sha PK
        text name
        text path "where it was read from, or empty"
        text entry "zip entry name, or empty"
        int auto "1 when committed without a click"
    }
    pending_files {
        int position PK "list order"
        text id "the entry ID"
        text path
        text entry "zip entry name, or empty"
        int folder "1 when it came from the statement folder"
        text edits "JSON: index, account, from, to"
    }
    backfill_marks {
        text account_id
        text kind "first, no-older or unavailable"
        int statement_id "first and no-older; 0 otherwise"
        text from_date "unavailable; empty otherwise"
        text to_date
    }
    dismissed_suggestions {
        text pattern PK "uppercase"
        text category PK
    }
    folder_files {
        text sha PK
        text name
        int recognised "0 is tried again at the next start"
    }
    folder_present {
        text name PK "in the folder when it was chosen"
    }
```

`categories` has no link: `txns.category` stores the category's name as text. Saving Settings › Categories (`ledger.EditCategories`) carries a rename or removal to unexported, unheld rows and to rules in the same transaction. `rules`, `settings`, `pending_files`, `backfill_marks`, `dismissed_suggestions`, `folder_files` and `folder_present` stand alone too. `folder_files` remembers every file picked up from the statement folder by its content, so it keeps files that were discarded or removed and names no `files` row. `backfill_marks` names its account and statement with no foreign key; `RemoveAccount` deletes the account's marks and `RemoveFile` its statements' marks in their transactions, and a mark naming a statement that is no longer the earliest counts for nothing. `txns.rule_id` names the rule that set the row's category, with no foreign key. When that rule is deleted it stays only on exported or held rows; on open rows `RemoveRule`'s re-check replaces or clears it in the same transaction. `rules` ids are `AUTOINCREMENT`, so never reused. It is NULL when the category was set by hand or by pairing, or the row is uncategorized; a `CHECK` keeps it NULL on an uncategorized row. Mirrored accounts are filled only by pairing: each row sent to one becomes a generated row there.

- **Schema changes** are numbered migrations in `internal/ledger`, tracked with `PRAGMA user_version`. A migration that has shipped is never edited; changes get a new one.
- **Backups:** `appcore.ConfirmExport` first copies the database to `backups\finex-<timestamp>.db` with `VACUUM INTO` (`ledger.Backup`, before the transaction, since `VACUUM INTO` can't run inside one) and keeps the newest 20 of those. The export record is what keeps a transaction from being exported twice, so it gets a copy before every change.
- **Reset export history:** `appcore.ResetExports` first copies the database to `backups\finex-before-export-reset-<timestamp>.db` (`ledger.BackupExportReset`, checked like Start over's copy); if the copy fails, nothing is reset. Then `ledger.ResetExports` clears every row's batch and hold and deletes the batches, and `appcore` runs the rules and pairing over the reopened rows, all in one transaction; then `appcore` drops the built and saved exports it keeps. The pruning above matches only `finex-<timestamp>.db`, so the app never deletes a `finex-before-export-reset-` backup.
- **Remove a statement file:** `appcore.RemoveFile` first copies the database to `backups\finex-before-remove-file-<timestamp>.db` (`ledger.BackupRemoveFile`, checked the same way and never pruned); if the copy fails, nothing is removed. Then `ledger.RemoveFile`, the rules and pairing run in one transaction, and `appcore` drops the built exports that aren't saved.
- **Start over:** `appcore.StartOver` first copies the database to `backups\finex-reset-<timestamp>.db` with `VACUUM INTO`, opens the copy and checks it with `PRAGMA quick_check`; if the copy fails, nothing is deleted. Then it deletes `finex.db` and opens a new empty one. It empties accounts, categories, files, statements, rows, rules, dismissed rule suggestions, pairs, pair rules, mirror refusals, backfill marks, export history and the statement folder with its switch and remembered files, and keeps the debug-log setting. The pruning above matches only `finex-<timestamp>.db`, so the app never deletes a `finex-reset-` backup.
- **Files list:** the files screen's list is written through to `pending_files` on every change: each entry's ID, source path (and zip entry name), whether it came from the statement folder, and the user's edits, never the file's contents. A commit deletes its row in the commit's transaction. On the first `Boot`, `appcore` lists each stored entry as `reading`, then re-reads and re-prepares each source in the background and re-applies the edits; a source that is gone comes back as an error entry, and an edit naming a removed account is dropped. Start over empties it with the rest of the database. In memory, an entry is `reading` until its file is read; Go refuses every change to it until then.
- **All-or-nothing writes:** each page write is one SQL transaction (`ledger.Atomic`) holding the user's change and everything it triggers: a file's statements with the rules and pairing run over them, an answer with the pairing after it, an export's batch with its categories, held rows and pairing. A conflict or error writes nothing. Saving an export writes the CSV to a temp file and renames it into place last inside the transaction. Start over is the exception: it deletes the database file, which can't be rolled back.

## Concurrency

The ledger has one writer. `appcore` runs operations one at a time under one lock, except reading files. `AddFiles`, `RetryFile` and the restore at `Boot` list each file as `reading` under a short lock, then parse the files (`ingest.Parse`, which runs pdftotext and touches no ledger) outside the lock, up to 4 at a time across all calls. Each result is applied under a short lock (`ingest.Check`, edits, save), so other calls never wait for a read. `SaveExport` also lets go of the lock while its Save dialog is open and checks the build again once it closes. A file dropped before `Boot` gets an error view with no ID and isn't listed. Reading one file is capped at 60 seconds, and a panic while parsing or checking it becomes that file's error. `Close` cancels the Core's context, which kills pdftotext in flight and stops every read from waiting on its parser, then waits for those readers before it closes the ledger. A look at the statement folder reads and parses outside the lock too, through the same 4 slots, and lists its files only once they are parsed. `Close` doesn't wait for it: a look uses the ledger only under the lock, after checking that the app isn't closing. A parser that ignores the context runs on detached and its result is dropped, so `Close` never hangs on it.

## Errors and logs

Errors returned from `internal/` packages are wrapped with `%w` and say which file or statement and which step failed. `appcore` turns them into sentences for the page. The debug log records the same context but never amounts, account numbers, names or descriptions from a statement.

## Tests

- `_test.go` files sit beside the code. Fixtures are in each package's `testdata/` and are synthetic only.
- Real statements are read from `FINEX_PRIVATE_SAMPLES`, with one subfolder per parser package (`rbcvisa/`, `wise/`, …). Tests that need them skip when it's unset. Nothing from those files is printed except file names.
- The page's logic lives in small TypeScript modules tested with `node --test` (`npm test`), which runs the `.ts` files directly. `page.test.ts` fails when `index.html` doesn't link a stylesheet in the frontend folder.
- `internal/repocheck` fails on a form feed byte in a tracked text file, and on a backslash-f escape in `.go` and `.ts` source (a Windows path such as `backups\finex-reset-` loses its backslash that way).

## Building

`npm ci` and `npm run build` in `cmd/finex/frontend`, then `go build ./cmd/finex` with `-tags desktop,production`, the same as vid-to-gif (full commands in `docs/building.md`). The `wails` CLI isn't needed: the page's only build step is `tsc`. That is why the app can live under `cmd/` instead of the root, where the Wails template puts it.

Releases are built by `.github/workflows/release.yml` on a pushed `vA.B.C` tag: it calls `ci.yml` (tests), fetches the pinned `pdftotext` (`build/fetchtools`), builds the exe and the MSI (`installer/`) and creates a draft GitHub release. See "Release" in `docs/building.md`.

# Architecture

## Repository layout follows go.dev's server-project shape

*Where:* repo root · *Updated:* 2026-11-26

The one command is `cmd/finex/`, with its page in `cmd/finex/frontend/`. All other code is in `internal/`, and there's no `pkg/`. Package names say what the code does (`ledger`, `reconcile`, `pairing`). No `util`, `common` or `models`. The full tree is in `docs/architecture.md`.

**Why:** this is the layout go.dev/doc/modules/layout recommends for a module with a command and private packages. Terraform does the same with about 60 packages under `internal/`. Nothing outside the app imports these packages, so `pkg/` would add a folder level and no meaning. Russ Cox has noted most of the ecosystem doesn't use it. The Wails template puts `main.go` at the root because the `wails` CLI builds from there. finex builds with plain `go build` like the user's vid-to-gif, so it doesn't need the root layout.

## Domain types live in `internal/statement`

*Where:* `internal/statement` · *Updated:* 2026-11-26

`statement` defines `Statement`, `Txn`, `Kind`, `Proof`, the `Parser` contract and the `Registry`. Parsers produce these values. The ledger, reconciliation and ingest consume them.

**Why:** every layer shares these types, and a named domain package reads well at the call site (`statement.Txn`). It avoids a catch-all `types` or `models` package, which the Go style guides advise against. It's also a small leaf package, so parsers depend on it alone, not on the ledger.

## Parsers are listed explicitly

*Where:* `internal/parsers/parsers.go` · *Updated:* 2026-11-26

`parsers.Registry()` builds the registry from one literal list of each parser package's `Parser()`. Parser packages don't register themselves in `init()`.

**Why:** a person can see every supported format in one place, and tests can build a registry with any subset. Terraform's backends and Hugo's output formats use the same explicit style. Self-registration through blank imports (Caddy's style) hides the list and only pays off with build-tag selection, which finex doesn't need.

## Accounts and categories live in the SQLite ledger

*Where:* `internal/ledger` · *Updated:* 2026-11-26

The Wallets screen's accounts (institution, kind, formats, currency, Spendee wallet, matching hint, start date) and the category list are tables in `finex.db`, next to the files, statements and transactions. No JSON config file exists.

**Why:** the user chose this. With one file, a backup or restore can never hold transactions whose account is missing. Foreign keys enforce the rule that an account with exported transactions can't be removed. Hand-editing the config isn't a goal, because the Wallets screen replaces it.

## One writer, all-or-nothing commits, backup before export confirm

*Where:* `internal/ledger`, `internal/appcore` · *Updated:* 2026-12-02

Only `internal/ledger` opens the database. Each page write, with the rules and pairing it triggers, is one SQL transaction (`ledger.Atomic`). `ConfirmExport` copies the database to `backups\` with `VACUUM INTO` (keeping the newest 20) before it records a batch. Schema changes are numbered migrations tracked with `PRAGMA user_version`, which is the pattern vid-to-gif's shelf uses.

**Why:** silently dropping, merging or double-exporting a transaction is an anti-goal. Partial commits would allow the first. Losing the export record would allow the last, since Spendee doesn't dedupe imports.

## The desktop shell, `appcore` and `categorize` are in the layer list

*Where:* `docs/architecture.md` · *Updated:* 2026-11-27

`cmd/finex`, `appcore` and `categorize` exist. `debuglog` is a foundation (layer 7), because `appcore` imports it. `cmd/finex` builds the parser registry and finds `pdftotext` with `pdftext`, then passes `appcore` the registry and an extract function, so `appcore` imports neither `parsers` nor `pdftext`. The ledger holds `rules` and `settings` tables (migration 3).

**Why:** keeping the file system and program lookups in `cmd/finex` leaves `appcore` testable with a fake PDF reader and any registry.

## Test-helper packages may import upward

*Where:* `internal/ledger/ledgertest`, `internal/parsers/parsertest` · *Updated:* 2026-11-30

`ledgertest` and `parsertest` are imported only from `_test.go` files and may import any package their tests need, even one above them in the layer list (`parsertest` uses `reconcile.Chain`). `docs/architecture.md` states the exemption.

**Why:** tests sit above every layer, so the rule that production code never imports upward doesn't apply to them. Reusing `reconcile.Chain` keeps one chain rule instead of a copy in the helper.

## `repocheck` guards tracked files against form feeds

*Where:* `internal/repocheck` · *Updated:* 2026-11-30

`internal/repocheck` has only test files. `TestNoFormFeedsInTrackedFiles` reads every file `git ls-files` lists, skipping `testdata`, `node_modules` and `js` directories and binary files (any with a NUL byte), and fails on a form feed byte (0x0C), naming the file and line. For `.go` and `.ts` files it also fails on a backslash-f escape outside a `//` comment line, which a string literal turns into a form feed. `TestScanFindsFormFeeds` feeds `scan` known-bad input, so the check can fail.

**Why:** a Windows path such as the backup folder joined to `finex-reset-` loses its backslash when a tool or a string literal reads backslash-f as a form feed. It reached the docs twice and a page string once, and each time the text looked right in review. A check over the whole tree catches it wherever it lands.

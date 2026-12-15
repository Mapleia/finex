# finex export formats Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use the repo skill `finex-waves` to execute this plan wave by wave.

**Goal:** Import files in a chosen format (Spendee or YNAB), a spreadsheet export of every account, and a reset of export history.

**Architecture:** Formats are values in package `export`, one file each; `Build` takes one. `export.Sheet` writes all accounts without touching the ledger. `ledger.ResetExports` clears batches and holds; appcore backs up first and drops its kept builds. The page reads the format's name and mapping from Go and stops saying "Spendee" where any app is meant.

**Tech Stack:** Go 1.26 (`encoding/csv`), modernc SQLite, TypeScript page.

**Spec:** `docs/superpowers/specs/2026-12-15-export-formats-design.md` (binding).

## Global Constraints

- **Dependencies:** CLAUDE.md's list. No new modules or npm packages.
- **Spendee's file is byte-identical** to today's for the same rows. Its existing tests move with it and must pass unchanged in their expectations.
- **Format IDs:** `spendee`, `ynab`. Settings key `export_format`; missing means `spendee`.
- **YNAB header:** `Date,Payee,Memo,Outflow,Inflow`; date `2006-01-02`.
- **Sheet header:** `Date,Account,Wallet,Description,Category,Labels,Amount,Currency,Transfer with,Checked,Note`; UTF-8 BOM; date `2006-01-02`; labels joined with `, `; Checked `yes`/`no`.
- **Reset backup name:** `backups\finex-before-export-reset-<timestamp>.db`.
- **Synthetic values only** in tests, docs and commits. TDD with RED in the report. Reuse section in every report.

## Review Focus

1. **Spreadsheet formula injection.** A description, category, label, wallet or note starting with `=`, `+`, `-` or `@` runs as a formula in Excel and Sheets. Expected: Sheet prefixes such text cells with `'`; the Amount column is not touched. (Plan's call, beyond the spec.) Test: T1 `TestSheetFormulaCells`.
2. **Zero-decimal and negative amounts in YNAB.** A JPY account and a refund. Expected: amounts use the account's decimals; Outflow holds the absolute value with no sign. Test: T1 `TestYNABAmounts`.
3. **Reset while a saved export waits for Confirm.** Expected: Confirm afterwards is refused (no kept build), the rows aren't held, nothing is recorded. Test: T3 `TestResetExportsDropsKept`.
4. **Sheet is read-only.** Expected: batches, held flags and the kept builds are the same before and after. Test: T1 `TestSheetWritesNothing`, T3 `TestSaveSheet`.
5. **Format ID from the page, or a stored one finex doesn't know.** Expected: `SetExportFormat("x")` is refused and stores nothing; a stored unknown value makes `BuildExport` and `Settings` return an error naming it. Test: T3 `TestExportFormatSetting`.

---

## Wave 1 (T1 and T2 share no files)

### Task 1: Formats, YNAB and the spreadsheet export (opus)

Owns: `internal/export/` (delete `internal/export/spendee/`, add `format.go`, `spendee.go`, `ynab.go`, `sheet.go` and their tests), the two lines in `internal/appcore/wallets.go` that call `export.Build` and read the mapping, `docs/architecture.md` (the export package paragraph), and the export entry in `docs/changelog/` (grep headings for the area file).

**Interfaces — Produces:**
- `type Row struct { Date time.Time; Amount money.Minor; Payee, Category string; Labels []string; Note string }` — Payee is the description; Note is only what finex adds (transfer note, foreign suffix). Spendee's Note column is Payee, then Note after a space when both are set; a blank description keeps today's transfer note. Spendee bytes stay unchanged.
- `type Format struct { ID, Name string; Categories bool; Mapping []string; Write func(io.Writer, []Row, int) error }`
- `var Formats = []Format{Spendee, YNAB}`; `func FormatByID(id string) (Format, bool)`
- `func Build(led *ledger.Ledger, acct ledger.Account, today time.Time, f Format) (File, error)` — the uncategorized refusal and `NewCategories` only when `f.Categories`.
- `func Sheet(led *ledger.Ledger, w io.Writer) (rows int, err error)` — rows written, header excluded.

Appcore keeps working by passing `export.Spendee` and `export.Spendee.Mapping`; T3 wires the setting.

- [ ] **Step 1: Write the failing tests** in `internal/export/`:
  - Move `spendee_test.go` to package `export`; expectations unchanged.
  - `TestYNABWrite`: header `Date,Payee,Memo,Outflow,Inflow`; row `2026-01-05` −12.34 "Coffee" → `2026-01-05,Coffee,,12.34,`; +500.00 → Inflow `500.00`; 0 → Inflow `0.00`; a transfer note and a foreign suffix land in Memo.
  - `TestYNABAmounts`: decimals 0 → `1200`, never `-`.
  - `TestBuildFormat`: an uncategorized row → `ErrUncategorized` with `Spendee`; with `YNAB` the build succeeds and `NewCategories` is empty.
  - `TestFormatByID`: `spendee` and `ynab` found; `""` and `"x"` not.
  - `TestSheet`: two accounts (ledgertest helpers), one paired transfer, one account with a blocker → BOM, header, rows in date/account/ID order, `Transfer with` names the other wallet, Checked `yes` and `no`, labels `a, b`, returned count.
  - `TestSheetEmpty`: header only, count 0.
  - `TestSheetFormulaCells`: description `=SUM(A1)` → `'=SUM(A1)`; amount `-5.00` unchanged.
  - `TestSheetWritesNothing`: one exported and one held row; batch rows and held flags equal before and after.
- [ ] **Step 2: Run** `go test ./internal/export/ -count=1` — FAIL (undefined `YNAB`, `Sheet`, `FormatByID`).
- [ ] **Step 3: Implement** in the files above. Reuse `money.Format`, `money.DecimalsOf`, `ledger.CheckLabel`, `Blockers`, `led.PairPartners`, and Build's existing note logic (move it into a helper Build and Sheet share).
- [ ] **Step 4: Run** `go vet ./... && go test ./internal/export/ ./internal/appcore/ -count=1` — PASS.
- [ ] **Step 5: Commit** `export: formats (Spendee, YNAB) and the spreadsheet export`.

### Task 2: Reset export history in the ledger; "exported" wording in Go (sonnet)

Owns: `internal/ledger/records.go`, `internal/ledger/backup.go`, `pairs.go`, `accounts.go`, `internal/categorize/*.go`, their tests, `cmd/finex/frontend/src/models.d.ts` and `categories-state.ts` (+test) for the one renamed field, and the ledger entry in `docs/changelog/`.

**Interfaces — Produces:**
- `func (l *Ledger) ResetExports() error` — one transaction: `UPDATE txns SET batch_id=NULL, held=0`, `DELETE FROM batches`. Nothing else changes.
- `func (l *Ledger) BackupExportReset(dir string, now time.Time) (string, error)` — `snapshot(dir, "finex-before-export-reset", now)`, like `BackupReset`.
- `categorize.LabelChange.InSpendee` renamed `Exported`; regenerate `models.d.ts` with `go test ./internal/appcore/ -run TestTSModels -update`.

- [ ] **Step 1: Write the failing tests:**
  - `TestResetExports`: an account with two batches (one with an opening and anchor), a held row, a pair and a rule → after reset, `HasBatch` false, `ExportAnchor` not found, no row has a batch or hold; rules, pairs, categories, labels and statements unchanged.
  - `TestResetExportsEmpty`: no batches → nil error.
  - `TestBackupExportReset`: file name starts `finex-before-export-reset-` and the copy opens.
  - Existing tests asserting "already in Spendee" or "in Spendee or a saved export" now expect "already exported" and "exported or in a saved export".
- [ ] **Step 2: Run** `go test ./internal/ledger/ ./internal/categorize/ -count=1` — FAIL.
- [ ] **Step 3: Implement.** Error and comment text says "exported" where it said "in Spendee". `Account.Wallet`'s comment: "the wallet or account name in the budgeting app".
- [ ] **Step 4: Run** `go vet ./... && go test ./internal/... -count=1`, then in `cmd/finex/frontend`: `npm run build && npm test` — PASS.
- [ ] **Step 5: Commit** `ledger: reset export history; say exported, not in Spendee`.

## Wave 2

### Task 3: The format setting, Save for a spreadsheet, and reset in appcore (sonnet)

Owns: `internal/appcore/wallets.go`, `settings.go`, `appcore.go`, their tests, `cmd/finex/wallets.go`, `cmd/finex/settings.go`, `cmd/finex/frontend/src/api.d.ts`, `models.d.ts`, `docs/architecture.md` (appcore and Settings paragraphs, the data-flow diagram and the Backups text), and the appcore entry in `docs/changelog/`. Also reword the remaining "in Spendee" text in appcore and pairing: the user-visible message in `internal/appcore/categorize.go` (and its test), and comments in `internal/appcore/transfers.go`, `wallets.go` and `internal/pairing/pairing.go`.

**Interfaces — Consumes:** T1's `Format`, `FormatByID`, `Build(..., f)`, `Sheet`; T2's `ResetExports`, `BackupExportReset`.

**Produces (bound methods, mirrored in `api.d.ts`):**
- `ExportSettings() (ExportSettingsView, error)` with `ExportSettingsView{ Format string; Formats []FormatView }`, `FormatView{ ID, Name string }`.
- `SetExportFormat(id string) error` — refuses an ID `FormatByID` doesn't know; stores it under `export_format`.
- `ExportView` gains `App string` (the format's Name) and `Categories bool`; `Mapping` is the chosen format's.
- `SaveSheet() (bool, error)` — save dialog, default name `finex YYYY-MM-DD.csv` from `cfg.Now`; writes via `Sheet` to a temp file beside the path then renames; returns false when cancelled. An empty ledger returns the error `Nothing to export.` without a dialog.
- `ResetExports() (string, error)` — backs up with `BackupExportReset` (refuses on failure), calls `ResetExports`, clears `c.exports`, emits the same refresh event Confirm emits, returns the backup path.

- [ ] **Step 1: Write the failing tests** in `internal/appcore/`:
  - `TestExportFormatSetting`: default `spendee`; set `ynab` → `ExportSettings` and the next build use YNAB (CSV header `Date,Payee,...`, `App` "YNAB"); `SetExportFormat("x")` refused and stored value unchanged; a stored `x` (via the ledger) → `BuildExport` and `ExportSettings` error naming `x`.
  - `TestBuildExportYNABUncategorized`: an uncategorized row builds with YNAB.
  - `TestSaveSheet`: pick returns a temp path → file starts with the BOM and the header; kept builds unchanged; pick `""` → false and no file; empty ledger → `Nothing to export.` and pick never called.
  - `TestResetExports`: after a confirmed export, reset returns a path under `backups` named `finex-before-export-reset-*`; the next `BuildExport` has a starting amount again.
  - `TestResetExportsDropsKept`: build and save, reset, then `ConfirmExport` errors and no batch exists.
  - `TestResetExportsBackupFails`: a backup dir that can't be written → error, batches still there.
- [ ] **Step 2: Run** `go test ./internal/appcore/ -count=1` — FAIL.
- [ ] **Step 3: Implement.** Reuse `call`, `c.led.Setting`/`c.setSetting`, the temp-file-then-rename pattern of `writeExport`, `StartOver`'s backup-then-act order, and `SaveExport`'s dialog code in `cmd/finex/wallets.go` (one shared dialog helper for both). Add the new view types to `pageTypes` in `tsmodels_test.go` and regenerate `models.d.ts`.
- [ ] **Step 4: Run** `go vet ./... && go test ./... -count=1`, then `npm run build && npm test` in `cmd/finex/frontend` — PASS.
- [ ] **Step 5: Commit** `appcore: export format setting, spreadsheet export, reset export history`.

## Wave 3

### Task 4: Page: Settings controls, spreadsheet button, wording (sonnet)

Owns: `cmd/finex/frontend/src/settings.ts`, `settings-state.ts`, `wallets.ts`, `wallets-state.ts`, `categories.ts`, `categories-state.ts`, `transfers.ts`, `transfers-state.ts`, their tests, `index.html` if needed, `PRODUCT.md`, and the page entry in `docs/changelog/`.

**Interfaces — Consumes:** T3's bound methods and `ExportView.App`/`Categories`.

- [ ] **Step 1: Write the failing tests** (`*-state.test.ts`):
  - `editLock` of an exported row → `"Exported"`.
  - the row filter field `notExported` replaces `notInSpendee`; its label `Only not exported`.
  - the categories note and column say "exported" (no "Spendee" in the returned strings).
  - a state helper builds the import text from an `ExportView`: confirm button `I imported it into ${App}`; starting amount text `Set this as the starting balance in ${App} before you import.`; the new-categories warning only when `Categories` and non-empty, reading `${App} will create these categories: …`.
  - the reset confirm text names the backup folder and lists the four effects in the spec.
- [ ] **Step 2: Run** `npm test` — FAIL.
- [ ] **Step 3: Implement.** Settings: a "Budgeting app" select from `ExportSettings` (saving calls `SetExportFormat`, a failure shows its raw text in a toast), and "Reset export history" with the existing `confirm.ts` dialog, then a toast with the backup path. Wallets screen: "Export all for a spreadsheet" button calling `SaveSheet`; the toast shows the error text raw. The wallet detail column header "Exported". No user-visible "Spendee" left except the format's Name from Go. PRODUCT.md: Spendee and YNAB import files plus the spreadsheet export.
- [ ] **Step 4: Run** `npm run build && npm test`; `grep -rn Spendee cmd/finex/frontend/src --include=*.ts | grep -v test` prints nothing.
- [ ] **Step 5: Commit** `page: budgeting app setting, spreadsheet export, reset, exported wording`.

---

After the plan: the main session updates `docs/readme-status` (README, CONTRIBUTING) and the wiki drafts to describe Spendee, YNAB and the spreadsheet export.

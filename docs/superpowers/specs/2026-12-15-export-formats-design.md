# Export formats design

Approved: 2026-12-15.

## Intent

finex exports only Spendee CSVs today. People who budget in other apps, or in a spreadsheet, should get the same bank-checked rows in a file their tool takes. finex is also a consolidator: one file holding every account is useful on its own, for Sheets or Excel.

Other formats arrive later as issues or PRs. Adding one should be one Go file and its test.

## Goals

- Named import formats: **Spendee** (today's file, unchanged) and **YNAB**. One is chosen for all of finex in Settings; the default is Spendee, so existing setups don't change.
- A **spreadsheet export**: one CSV with every row of every account, written fresh each time, never recorded, never locking a row.
- A **reset of export status**: forget every export, so the next import file of each wallet starts from its first row, for someone moving to a new app.
- Wording that says "exported" instead of "in Spendee" wherever the target app doesn't matter.

## Non-goals

- User-made templates or a column editor. A "custom columns" format can be one more format later if people ask.
- A target app per wallet.
- QIF, OFX or QFX output.
- A date range on the spreadsheet export; the spreadsheet filters.
- Hiding the categorize screens for YNAB users: categories still feed the spreadsheet export.

## Anti-goals

- An import file that lets a row reach the app twice, or skips one. The batch rules (refuse while unproven, record on confirm, lock exported rows) stay as they are for every import format.
- A reset that loses data with no way back.
- A format that changes Spendee's file by a byte.

## Approaches

1. **Each format is a small Go file (chosen).** A format declares its name, writes its rows, gives the column-mapping hints the page shows, and says whether its app imports categories. Adding a format is one file and a test.
2. **Formats as data templates** (column list plus date format in a user-editable file). Lets users build formats without code, but needs a template language, loading and validation, and still can't say "this app ignores categories". Rejected for now.
3. **Spreadsheet export only**, keeping Spendee as the one import format. Least work, but doesn't make finex generic. Rejected.

The user picked 1.

## Design

### Formats (`internal/export`)

The format writers live in package `export`, one file each (`spendee.go`, `ynab.go`), replacing the `internal/export/spendee` package so a format needs no package of its own and shares `export.Row` without an import cycle.

```go
// Format is one import file layout.
type Format struct {
    ID         string   // stored in settings: "spendee", "ynab"
    Name       string   // shown: "Spendee", "YNAB"
    Categories bool     // the app imports categories: Build refuses uncategorized rows and reports new ones
    Mapping    []string // column-mapping hints for the app's import screen
    Write      func(w io.Writer, rows []Row, decimals int) error
}

// Formats lists the import formats, Spendee first.
var Formats []Format
```

`Row` is today's `spendee.Row` (Date, Amount, Category, Labels, Note) plus `Payee`. Build fills Payee with the description and Note as today (transfer note when the description is blank, foreign amount suffix).

Builder's call: the exact field set, as long as Spendee's output stays byte-identical (its existing tests pin it).

**Spendee:** today's writer and Mapping, unchanged.

**YNAB:** CSV with header `Date,Payee,Memo,Outflow,Inflow`. YNAB maps columns itself, so the header names are hints, and the Mapping text says so.
- Date `2006-01-02`.
- Payee: the description. Memo: the Note parts finex adds (transfer note, foreign amount), else blank.
- Outflow: the absolute amount when negative, else blank. Inflow: the amount when positive, else blank. A zero amount goes in Inflow as `0.00` (YNAB imports zero rows; finex never drops a row).
- No category or labels columns. `Categories: false`: Build doesn't refuse uncategorized rows and reports no new categories.
- Source: YNAB's guide, https://support.ynab.com/en_us/file-based-import-a-guide-Bkj4Sszyo.md (fields Date, Payee, Memo, Outflow, Inflow; categories never import; one account per import).

The starting amount works the same for every format: on a wallet's first export finex shows it, and the page text says to set it as the account's starting balance in the chosen app.

### The setting

Settings key `export_format`, value a Format ID; missing means `spendee`. An unknown stored value is an error on the Wallets screen, not a silent fallback. Go checks the ID the page sends against `Formats`.

Settings shows a select "Budgeting app" listing `Formats` by Name. Changing it affects files built afterwards; recorded exports stay recorded. A file already built and saved but not confirmed keeps its format.

### Build

`export.Build(led, acct, today, format)`. The uncategorized refusal and `NewCategories` run only when `format.Categories`. Everything else (blockers, batches, starting amount, held rows) is unchanged. The file name stays `<Wallet> YYYY-MM-DD.csv`.

### Spreadsheet export (`export.Sheet`)

```go
// Sheet writes every row of every account, oldest first, as one CSV for a spreadsheet.
func Sheet(led *ledger.Ledger, w io.Writer) error
```

- UTF-8 with a BOM, so Excel reads accents.
- Header: `Date,Account,Wallet,Description,Category,Labels,Amount,Currency,Transfer with,Checked,Note`.
  - Date `2006-01-02`; Amount signed, in the account's decimals; Labels joined with `, `.
  - Transfer with: the other side's wallet when the row is in a live pair, else blank.
  - Checked: `yes` when the account has no export blockers (`Blockers` is empty) and the final balance check compared its rows with a statement closing balance, else `no`.
  - Note: the foreign amount suffix, as in import files.
- Includes exported, unexported, held and mirrored rows. Order: date, then account ID, then row ID.
- No batch, no hold, no ledger write.
- An empty ledger writes the header only; the page says "Nothing to export" instead of saving.

Wallets screen gets a button "Export all for a spreadsheet". It opens a save dialog (default name `finex YYYY-MM-DD.csv`) and writes the file. It works whatever format is chosen.

### Reset export status

`ledger.ResetExports()` in one SQL transaction: `UPDATE txns SET batch_id=NULL, held=0`, `DELETE FROM batches`. Before it, appcore backs the ledger up with a new `backups\finex-before-export-reset-<timestamp>.db` snapshot (the existing `snapshot` helper, as `BackupReset` does) and refuses if the backup fails. appcore also drops the built and saved exports it keeps in memory, so a file built before the reset can't be confirmed after it. The reset covers every wallet at once.

Effects, stated in the confirm dialog:
- every wallet's next import file starts from its first row, with a fresh starting amount;
- exported rows become editable again (categories, pairs, mirrors);
- any saved, unconfirmed export is dropped;
- a backup is kept at <path>.

Settings gets a "Reset export history" button under the format select, with that confirm. Builder's call: the exact confirm copy, in the page's existing confirm style.

### Wording

Text that means "exported to the budgeting app" says "exported" or names the chosen format (`Name`): "I imported it into YNAB", "Only not exported", the Wallets column header "Exported", "In Spendee" counts become "Exported". The Spendee-only text (starting amount in wallet settings, "Spendee will create these categories") shows only for Spendee, or uses Name where it holds for any app. Go error text "already in Spendee" becomes "already exported". `ledger.Account.Wallet` keeps its name; its comment says "the wallet or account name in the budgeting app".

PRODUCT.md and README describe Spendee and YNAB import files plus the spreadsheet export.

## Checks that must exist

- Spendee's file bytes are unchanged (existing tests).
- YNAB: outflow, inflow, zero, foreign suffix, transfer memo, header.
- Build with YNAB accepts uncategorized rows and reports no new categories; with Spendee still refuses them.
- Sheet: BOM, header, every account, pair partner, Checked yes and no, no ledger change (batch and held counts before and after), empty ledger.
- ResetExports clears batches and held rows and nothing else; a failed backup resets nothing; after a reset, Build computes a starting amount again.
- An unknown format ID from the page is refused; an unknown stored ID is an error.

## Left to the builder

File split inside `internal/export`, the Row field set, page layout of the new controls, confirm copy, and the order of work.

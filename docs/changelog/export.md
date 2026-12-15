# Export

## Import formats

*Where:* `internal/export/format.go`, `spendee.go`, `ynab.go` · *Updated:* 2026-12-15

An `export.Format` is one budgeting app's import layout: ID, Name, whether the app imports categories, the import steps (`Steps`: what to do on the app's import screen, `{wallet}` standing for the wallet's name), and a `Write` func. `export.Formats` lists them, Spendee first; `FormatByID` looks one up and finds nothing for `""`. Each format is one file in package `export` and shares `export.Row`: Payee is the bank's description, Note only what finex adds (the transfer note on a paired row with a blank description, the foreign suffix); `Transfer` marks a Note that starts with the transfer note. `Build` takes the format; only one with `Categories` refuses uncategorized rows and fills `NewCategories`.

**Why:** adding a format should be one Go file and its test, with no package of its own and no import cycle over `Row`. Keeping the description and finex's additions apart lets each format put them where its app expects.

## The YNAB CSV layout

*Where:* `internal/export/ynab.go` · *Updated:* 2026-12-15

Header `Date,Payee,Memo,Outflow,Inflow`; dates `YYYY-MM-DD`. Payee is the description, Memo the Note. A negative amount goes in Outflow without its sign; zero and positive amounts go in Inflow (`0.00`). No category or labels columns.

**Why:** YNAB's file import (support.ynab.com, "File-based import: a guide") takes these fields and never imports categories, so YNAB builds don't refuse uncategorized rows. YNAB imports zero rows, and finex never drops one.

## The spreadsheet export

*Where:* `internal/export/sheet.go` · *Updated:* 2026-12-15

`export.Sheet` writes every row of every account, exported or not, held and mirrored included, ordered by date, account ID, then row ID. UTF-8 with a BOM; header `Date,Account,Wallet,Description,Category,Labels,Amount,Currency,Transfer with,Checked,Note`. Labels are joined with `, `. Transfer with is the other side's wallet for a row in an unrefused pair. Checked is `yes` only when the account has no `Blockers` and the final balance check compared its rows with a statement's closing balance; else `no`, so an account with no statements or no closing balance reads `no`. Note is the same Note the import files use. Every cell but Amount that starts with `=`, `+`, `-`, `@`, tab or CR gets a leading `'`. It writes nothing to the ledger and returns the row count.

**Why:** finex is a consolidator, and one file of every account is useful in Sheets or Excel on its own. The BOM makes Excel read accents. Descriptions come from bank files, so a cell must never run as a formula; Amount is left alone because its minus sign is a number.

## The Spendee CSV layout

*Where:* `internal/export/spendee.go` · *Updated:* 2026-12-15

`export.Spendee` writes the header `Date,Type,Category,Amount,Labels,Note`, then one line per row. Dates are `YYYY/MM/DD`. Type is `Income` for a positive amount, else `Expense`. Amounts are signed plain decimals with the wallet currency's decimals (`-1.23`, JPY `-1000`). Labels are joined with `,` in one quoted field. The Note column is the Payee, then the Note after a space; a transfer Note replaces the blank Payee. The bytes match the file before formats existed, including the leading space on a foreign amount after a blank description. `Spendee.Steps` lists what to do on Spendee's import screen, including how each column is matched.

**Why:** an import test on 2026-11-27 showed Spendee reads this layout with the "Year/Month/Day" date format and splits the Labels field on commas. A comma inside a label would silently become two labels, so a label containing one, or a blank one, is refused.

## Blockers: which statements stop an export

*Where:* `internal/export/export.go` · *Updated:* 2026-11-28

`export.Blockers` returns one `Blocker` (statement ID and reason) for each statement with reconciliation problems and no accept note, then one for each break `reconcile.Chain` finds where the later statement has no accept note (the blocker is on the later statement), then the final-balance check on the latest statement with a closing balance (`reconciliation.md`). Each reason names the statement's period. `Blockers` and `MaybeTransfers` take the `ledger.Account` the caller already loaded and refused blank for. Accepting a statement removes its blocker.

**Why:** the wallets overview must name each red statement so the user can open and accept it, and `Build` refuses on the same list. One function serves both, so they can't disagree.

## What Build exports, and when it refuses

*Where:* `internal/export/export.go` · *Updated:* 2026-11-27

`export.Build` works on one account and format and changes nothing in the ledger. It refuses with a `BlockedError` (reasons in the blockers' order) when `Blockers` lists any statement. The rows are every unexported transaction of the account; no rows gives `ErrNothing`, and for a format that takes categories any row without a category gives `ErrUncategorized` with the count. The `Start` date plays no part, so a row dated before it is exported like any other. A foreign row's Note is `(MYR 20.00 @ 0.314000)`, so Spendee's note reads `<description> (MYR 20.00 @ 0.314000)` (currency, printed foreign amount in that currency's decimals, rate as printed). The file is named `<Wallet> YYYY-MM-DD.csv` from today's date, with `<>:"/\|?*` and control characters replaced by `_`. For such a format `File.NewCategories` lists, sorted and once each, the categories in the file that aren't in `ledger.Categories()`.

**Why:** a statement that doesn't add up may be missing rows and Spendee can't take back an import, so the export waits until the user has looked and written a note. Leaving rows out for being before `Start` would make the Spendee wallet differ from the institution, with no start-date field in Spendee to explain it. Spendee creates a category for any name it hasn't seen, so a typo becomes a stray category; showing unfamiliar names before the import lets the user catch it.

## The starting amount is set in Spendee, not exported

*Where:* `internal/export/export.go`, `internal/appcore/wallets.go`, `cmd/finex/frontend/src/wallets.ts` · *Updated:* 2026-12-14

The CSV holds only real transactions; finex exports no opening-balance row. The wallet's starting amount is shown instead, and the user types it into the wallet's settings in Spendee: on the export panel before the first export, and always on the wallet screen. Until the account has a confirmed batch, the amount is the `Opening` of the account's earliest statement (by `From`) that prints one, less the sum of the stored rows posted before that statement's `From`. A row's posting date is used, or its date when it has none, because statement periods are in posting dates: a card purchase on Jan 30 posted Feb 1 is on the February statement and inside its printed opening. `File.Opening` carries it on the first export (nil when zero) and Confirm stores it with the first batch; after that, `StartingAmount` reads the stored amount. The file's `Anchor` is that statement's `From`, set on the first export only. When no statement prints an opening, Build fails with "no opening balance is known", except for investment and mirrored accounts (below), and the wallet screen shows no starting amount.

**Why:** an account can be older than its oldest available statement, and Spendee has its own starting-amount setting for that; an imported row on top of it would count the balance twice. The Spendee wallet must still reach the real balance before the first row. Every stored row is exported, so that balance plus all rows reaches the real balance, with each row counted once even when statements overlap (Wise range exports). An earlier statement that prints no opening may still have stored rows before the first printed opening, so they are taken out of it. A later statement's own opening would be wrong with overlaps: a row stored from an earlier file isn't stored again under the later one.

## Investment and mirrored wallets open at 0

*Where:* `internal/export/export.go` · *Updated:* 2026-11-29

For an `investment` or `mirrored` account whose statements print no opening, the starting amount is 0, and the first export's `Anchor` is the earliest statement's `From`. A mirrored wallet's statements are the generated ones, which never print an opening. An investment account whose statements print an opening uses it like any other account.

**Why:** a TFSA, RRSP or GIC wallet in Spendee tracks net contributions, not market value, so it starts empty. Refusing a missing opening would leave those wallets unexportable.

## Confirm backs up before it records

*Where:* `internal/appcore/wallets.go`, `internal/export/export.go` · *Updated:* 2026-12-02

`ConfirmExport` runs after the user has imported the file into Spendee. It runs `ledger.Backup` first and only on success calls `export.Confirm`, which calls `ledger.ConfirmBatch` with the file's transaction ids, opening amount and anchor. A failed backup records nothing, so the same file can be confirmed again. The backup sits in `appcore`, not `export.Confirm`, because `export.Confirm` runs inside a transaction and `VACUUM INTO` can't.

**Why:** the batch record is the only thing keeping a row from going into Spendee twice, and a copy from just before each change lets a mistaken confirm be undone by restoring it.

## Save checks a fresh build; Confirm records the saved file

*Where:* `internal/appcore/wallets.go` · *Updated:* 2026-12-03

The wallets screen exports in three calls keyed by account ID only. `BuildExport` runs `export.Build` and keeps the file in Go. `SaveExport` builds again and refuses ("The ledger changed since this export was built. Build it again.") unless the CSV, transaction ids and new-category list match the kept build, then asks for a path. The Save dialog runs without the Core's lock, so background reads and `Close` don't wait on it; once it returns, `SaveExport` takes the lock and runs the same checks again, then writes the CSV and marks the build saved; its rows are held (`ledger.Hold`) so pairing can't change them before Confirm. When the file has `NewCategories`, the panel lists them with a "These names are right" checkbox and `SaveExport` refuses unless it is ticked. `ConfirmExport` ("I imported it into <App>", the format's name from `ExportView.App`) refuses unless that build was saved, then calls `export.Confirm` on the saved build itself (backups in `<DataDir>\backups`), adds the build's new category names to the category list and forgets the build, so a second Confirm is refused. It doesn't rebuild; `ledger.ConfirmBatch` still refuses ids that are gone, already exported or repeated. A cancelled save dialog leaves Confirm refused. Blocked, uncategorized and nothing-new builds come back as plain sentences (`Nothing new.`). The panel lists the chosen format's import steps from `ExportView.Steps`.

**Why:** a batch recorded for rows other than those in the imported file puts the Spendee wallet off for good, and the page could send a stale or forged file, so Go never takes the file or ids from the page. Before saving nothing has reached Spendee, so a ledger change since the build is refused and the user builds again. Confirm comes after an import Spendee can't undo, so the saved file is what Spendee holds and what gets recorded; asking for a new build there would leave the imported rows unrecorded and the new file would import them twice. The cost: a row edited between Save and Confirm is recorded as exported in its saved form, which the next balance check shows. The ticked names join the list so the next export doesn't flag them again.

## Transfers in Spendee

*Where:* `internal/export/export.go` · *Updated:* 2026-12-03

A pair goes out as two ordinary rows: an Expense on the wallet the money left and an Income on the wallet it reached, both in category `Transfer`, with the bank's description as the note. Only a paired row whose description is empty after trimming gets `Transfer to <other wallet>` (negative) or `Transfer from <other wallet>` (positive), the foreign suffix still following; an unpaired empty description stays empty. `Build` reads `ledger.PairPartners` once per build.

`export.MaybeTransfers` counts the account's rows that are unexported, in no unrefused pair, and uncategorized, `Transfer` or categorized by a rule (`ledger.Txn.Movable`); `Build` puts it in `File.MaybeTransfers` and it never blocks a build. In a successful build of a format that takes categories only `Transfer` and rule-set rows can count, since uncategorized rows are refused.

**Why:** Spendee's CSV import has no transfer type, so a transfer arrives as one row per wallet. The bank's wording is what the user recognises, so it stays; an empty note would say nothing. A row's counterpart may sit in a bank whose files aren't imported yet, and pairing doesn't depend on import order, so the export warns instead of waiting for files that may never come.

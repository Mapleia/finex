# Export

## The Spendee CSV layout

*Where:* `internal/export/spendee` · *Updated:* 2026-11-27

`spendee.Write` writes the header `Date,Type,Category,Amount,Labels,Note`, then one line per row. Dates are `YYYY/MM/DD`. Type is `Income` for a positive amount and `Expense` otherwise. Amounts are signed plain decimals with the wallet currency's decimals (`-1.23`, JPY `-1000`). Labels are joined with `,` in one quoted field, so a label that itself contains `,` is refused. `spendee.Mapping` lists how each column is matched on Spendee's import screen.

**Why:** an import test on 2026-11-27 showed Spendee reads this layout with the "Year/Month/Day" date format and splits the Labels field on commas. A comma inside a label would silently become two labels, so it's an error instead.

## Blockers: which statements stop an export

*Where:* `internal/export/export.go` · *Updated:* 2026-11-28

`export.Blockers` returns one `Blocker` (statement ID and reason) for each statement with reconciliation problems and no accept note, then one for each break `reconcile.Chain` finds where the later statement has no accept note. The blocker is on the later statement. Last comes the final-balance check on the latest statement with a closing balance (see "The latest closing balance must match the stored rows" in `reconciliation.md`). Each reason names the statement's period (`2024-02-01 to 2024-02-29`). Accepting the statement removes its blocker.

**Why:** the wallets overview must name each red statement so the user can open and accept it, and `Build` refuses on the same list. One function serves both, so the overview and the export can't disagree.

## New categories in a built file

*Where:* `internal/export/export.go` · *Updated:* 2026-11-27

`File.NewCategories` lists the categories written in the file that aren't in `ledger.Categories()`, sorted, each once. It includes `Opening balance` when the file has the opening row.

**Why:** Spendee creates a category for any name it hasn't seen, so a typo becomes a new category in the wallet. Showing the unfamiliar names before the import lets the user catch it.

## What Build exports, and when it refuses

*Where:* `internal/export/export.go` · *Updated:* 2026-11-27

`export.Build` works on one account and changes nothing in the ledger. In order:

1. It refuses with a `BlockedError` when `Blockers` lists any statement. The error's reasons are the blockers' reasons, in the same order.
2. The rows are every unexported transaction of the account. The account's `Start` plays no part: it only tells the backfill guide how far back statements are expected, so a row dated before it is exported like any other.
3. No rows gives `ErrNothing`. Any row without a category gives `ErrUncategorized`, with the count in the message.
4. The note is the description (a paired row with an empty one gets a transfer note, see "Transfers in Spendee"). A foreign row gets ` (MYR 20.00 @ 0.314000)` appended: currency, the printed foreign amount with that currency's decimals, then the rate as printed.

The file is named `<Wallet> YYYY-MM-DD.csv` from today's date, with `<>:"/\|?*` and control characters replaced by `_`.

**Why:** a statement that doesn't add up may be missing rows, and Spendee has no way to take back an import, so the export waits until the user has looked and written a note. Leaving rows out for being before `Start` would make the wallet in Spendee differ from the institution, and Spendee has no start-date field that could explain why.

## The opening-balance row

*Where:* `internal/export/export.go` · *Updated:* 2026-11-28

Until the account has a confirmed batch, Build puts one extra row first: category and note `Opening balance`, dated the first exported row's date. Its amount is the balance before the first stored row: the `Opening` of the account's earliest statement (by `From`) that prints one, less the sum of the stored rows posted before that statement's `From`. A row's posting date is used, or its date when it has none, because statement periods are in posting dates: a card purchase on Jan 30 posted on Feb 1 is on the February statement and inside its printed opening. It's left out when that amount is zero. The file's `Anchor` is that statement's `From`, set on the first export only, whether or not the row is left out. When no statement prints an opening balance, Build fails with an error saying no opening balance is known, except for an investment or mirrored account (see "Investment and mirrored wallets open at 0").

**Why:** the wallet in Spendee starts empty, so the first export must bring it to the real balance before the first row. Every stored row is exported, so the balance before the first row plus all the rows reaches the real balance, and each row counts exactly once even when statements overlap (Wise range exports). An earlier statement that prints no opening may still have stored rows, and those rows sit before the first printed opening, so they are taken out of it. Taking a later statement's own opening would be wrong with overlaps: a row already stored from an earlier file isn't stored again under the later one, so that opening plus the stored rows doesn't add up.

## Confirm backs up before it records

*Where:* `internal/export/export.go` · *Updated:* 2026-11-27

`export.Confirm` is called after the user has imported the file into Spendee. It runs `ledger.Backup` into the backup folder first, and only when that succeeds calls `ledger.ConfirmBatch` with the file's transaction ids, opening amount and anchor. A failed backup records nothing, so the same file can be confirmed again.

**Why:** the batch record is the only thing that keeps a row from going into Spendee twice. A copy of the ledger from just before each change means a mistaken confirm can be undone by restoring it.

## Save checks a fresh build; Confirm records the saved file

*Where:* `internal/appcore/wallets.go` · *Updated:* 2026-11-27

The wallets screen exports in three calls, all keyed by account ID only. `BuildExport` runs `export.Build` and keeps the file in Go. `SaveExport` builds again and refuses with "The ledger changed since this export was built. Build it again." unless the CSV, the transaction ids and the new-category list all match the kept build; then it asks for a path, writes the CSV and marks the build as saved. `ConfirmExport` ("I imported it into Spendee") refuses unless that build was saved, then calls `export.Confirm` on the saved build itself, with the backup folder `<DataDir>\backups`, adds that build's new category names to the category list, and forgets the build, so a second Confirm is refused. It doesn't rebuild. `ledger.ConfirmBatch` still refuses ids that are gone, already exported or repeated. A cancelled save dialog saves nothing and leaves Confirm refused. Blocked, uncategorized and nothing-new builds come back as plain sentences (`Nothing new.`). The panel lists the Spendee import steps, including `spendee.Mapping` column by column.

**Why:** a batch recorded for rows other than those in the imported file puts the Spendee wallet off for good. The page could send back a stale or forged file, so Go never takes the file or the ids from the page. Before saving, nothing has reached Spendee, so a ledger change since the build (a row recategorized) is refused and the user builds again. Confirm comes after the import, which Spendee can't undo, so the saved file is what Spendee holds and is what gets recorded. Refusing there and asking for a new build would leave the imported rows unrecorded, and the new file would import them a second time. The cost is that a row edited between Save and Confirm is recorded as exported in its saved form, which the next balance check shows.

## New category names need a tick and join the list on confirm

*Where:* `internal/appcore/wallets.go` · *Updated:* 2026-11-27

When the built file has `NewCategories` (it may include `Opening balance`), the export panel lists them with a "These names are right" checkbox, and `SaveExport` refuses unless it is ticked. Confirming adds those names to the category list, so the next export doesn't flag them again.

**Why:** Spendee creates a category for any name it hasn't seen, so a typo becomes a stray category in the wallet. After the import the names exist in Spendee, so the list should know them too.

## Investment and mirrored wallets open at 0

*Where:* `internal/export/export.go` · *Updated:* 2026-11-29

For an account of kind `investment` or `mirrored` whose statements print no opening balance, the first export opens at 0, so it has no opening-balance row, and its `Anchor` is the earliest statement's `From`. A mirrored wallet's statements are the generated ones `ledger.AddMirrorRows` writes, which never print an opening. An investment account whose statements do print an opening uses it like any other account. Other kinds still fail with "no opening balance is known".

**Why:** a TFSA, RRSP or GIC wallet in Spendee tracks net contributions (deposits less withdrawals), not market value, so it starts empty. Refusing a missing opening would leave those wallets unexportable.

## Transfers in Spendee

*Where:* `internal/export/export.go` · *Updated:* 2026-11-29

A pair goes out as two ordinary rows: an Expense on the wallet the money left and an Income on the wallet it reached, both in category `Transfer`. The note is the bank's description, as for any row. Only a paired row whose description is empty after trimming gets `Transfer to <other wallet>` (negative amount) or `Transfer from <other wallet>` (positive), using the other side's wallet name; the foreign suffix still follows. An unpaired row with an empty description keeps an empty note. `Build` reads `ledger.PairPartners` once per build.

**Why:** Spendee's CSV import has no transfer type, so a transfer can only arrive as one row per wallet. The bank's wording is what the user recognizes on the statement, so it stays; an empty note would say nothing, so the other wallet's name fills it.

## Rows that could still be transfers

*Where:* `internal/export/export.go` · *Updated:* 2026-11-29

`export.MaybeTransfers` counts the account's rows that are unexported, in no unrefused pair, and uncategorized or `Transfer`. `Build` puts the count in `File.MaybeTransfers`. It never blocks a build. A blank or unknown account ID is an error. In a successful build only the `Transfer` rows can count, since `Build` refuses uncategorized rows.

**Why:** a row's counterpart may sit in a bank whose files aren't imported yet, so a lone `Transfer` row may be fine or may later pair. Pairing doesn't depend on import order, so the export warns instead of waiting for files that may never come.

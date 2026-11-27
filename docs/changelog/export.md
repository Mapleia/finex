# Export

## The Spendee CSV layout

*Where:* `internal/export/spendee` · *Updated:* 2026-11-27

`spendee.Write` writes the header `Date,Type,Category,Amount,Labels,Note`, then one line per row. Dates are `YYYY/MM/DD`. Type is `Income` for a positive amount and `Expense` otherwise. Amounts are signed plain decimals with the wallet currency's decimals (`-1.23`, JPY `-1000`). Labels are joined with `,` in one quoted field, so a label that itself contains `,` is refused. `spendee.Mapping` lists how each column is matched on Spendee's import screen.

**Why:** an import test on 2026-11-27 showed Spendee reads this layout with the "Year/Month/Day" date format and splits the Labels field on commas. A comma inside a label would silently become two labels, so it's an error instead.

## What Build exports, and when it refuses

*Where:* `internal/export/export.go` · *Updated:* 2026-11-27

`export.Build` works on one account and changes nothing in the ledger. In order:

1. It refuses with a `BlockedError` when a statement has reconciliation problems and no accept note, or when `reconcile.Chain` finds a statement that doesn't open where the previous one closed and that later statement has no accept note. Each reason names the statement's period (`2024-02-01 to 2024-02-29`).
2. The rows are every unexported transaction of the account. The account's `Start` plays no part: it only tells the backfill guide how far back statements are expected, so a row dated before it is exported like any other.
3. No rows gives `ErrNothing`. Any row without a category gives `ErrUncategorized`, with the count in the message.
4. The note is the description. A foreign row gets ` (MYR 20.00 @ 0.314000)` appended: currency, the printed foreign amount with that currency's decimals, then the rate as printed.

The file is named `<Wallet> YYYY-MM-DD.csv` from today's date, with `<>:"/\|?*` and control characters replaced by `_`.

**Why:** a statement that doesn't add up may be missing rows, and Spendee has no way to take back an import, so the export waits until the user has looked and written a note. Leaving rows out for being before `Start` would make the wallet in Spendee differ from the institution, and Spendee has no start-date field that could explain why.

## The opening-balance row

*Where:* `internal/export/export.go` · *Updated:* 2026-11-27

Until the account has a confirmed batch, Build puts one extra row first: category and note `Opening balance`, dated the first exported row's date. Its amount is the balance before the first stored row: the `Opening` of the account's earliest statement (by `From`) that prints one, less the sum of the stored rows dated before that statement's `From`. It's left out when that amount is zero. When no statement prints an opening balance, Build fails with an error saying no opening balance is known.

**Why:** the wallet in Spendee starts empty, so the first export must bring it to the real balance before the first row. Every stored row is exported, so the balance before the first row plus all the rows reaches the real balance, and each row counts exactly once even when statements overlap (Wise range exports). An earlier statement that prints no opening may still have stored rows, and those rows sit before the first printed opening, so they are taken out of it. Taking a later statement's own opening would be wrong with overlaps: a row already stored from an earlier file isn't stored again under the later one, so that opening plus the stored rows doesn't add up.

## Confirm backs up before it records

*Where:* `internal/export/export.go` · *Updated:* 2026-11-27

`export.Confirm` is called after the user has imported the file into Spendee. It runs `ledger.Backup` into the backup folder first, and only when that succeeds calls `ledger.ConfirmBatch` with the file's transaction ids and opening amount. A failed backup records nothing, so the same file can be confirmed again.

**Why:** the batch record is the only thing that keeps a row from going into Spendee twice. A copy of the ledger from just before each change means a mistaken confirm can be undone by restoring it.

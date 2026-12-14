# Starting amount set in Spendee — design

**Status:** approved in chat, 2026-12-14. Short design (a small change).

## Why

The user has an RBC chequing account that is 14 years old, with statements for only 7. They'd rather set the wallet's opening value in Spendee's own wallet settings ("starting amount") than import an "Opening balance" row.

## Change

- **No "Opening balance" row.** `export.Build` no longer puts one in the CSV, for any wallet. The file holds only real transactions.
- **The amount is shown instead.** It's computed exactly as today: the earliest printed opening, less stored rows posted before it; 0 for investment and mirrored accounts without one.
  - **Export panel**, before a wallet's first export (no confirmed batch): `Spendee starting amount: <amount> <CCY>. Set this in the wallet's settings in Spendee before you import.`
  - **Wallet screen**, always: `Spendee starting amount: <amount> <CCY>`. After the first confirm, this is the amount recorded with that export.
  - A wallet that starts at 0 shows 0.
- **Confirm records the same opening amount and anchor as today.** Only the CSV and the screen change, so chain checks and the rest of export are untouched.
- **Spendee no longer gets an "Opening balance" category from finex.** `NewCategories` no longer lists it.

## Approaches considered

- **A per-wallet "row or Spendee setting" choice:** rejected; a setting answered once and never touched.
- **Keeping the row but hiding it:** rejected; it would double-count once the user sets the starting amount in Spendee.

## Notes

Wallets already exported and confirmed got their row then, so nothing changes for them in Spendee.

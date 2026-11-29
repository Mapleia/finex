## Wealthsimple activities CSV keeps money movements only

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

The parser reads Wealthsimple's `activities-export-YYYY-MM-DD.csv`, finding columns by header name (a UTF-8 BOM is allowed). It keeps rows whose `activity_type` is `MoneyMovement` and ignores trades, dividends and interest. `net_cash_amount` is taken as signed, positive into the account (assumed until checked against a real withdrawal). Detect gives Content when the header has `account_type`, `activity_type` and `net_cash_amount`, and Name on the file name alone.

**Why:** the TFSA and RRSP wallets track net contributions, so only cash moving in or out of an account matters. Trades and income stay inside the account.

## One Wealthsimple activities file gives one statement per account and currency

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

One export covers every account. Each (`account_type`, `currency`) pair becomes its own statement, sorted by account then currency, with `Account` = `account_type`, `IDMethod "content"` and `Kind Investment`. `From`/`To` are the first and last kept row dates; rows are sorted oldest first. An empty `account_type` or an unsupported currency on a kept row is a parse error. A file with no money movements gives no statements and no error.

**Why:** ingest matches each statement to its own wallet by `Account`, so a single drop fills the TFSA and RRSP wallets.

## Wealthsimple activities rows get a content SourceID with a counter

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

Each kept row's SourceID is `account|currency|date|amountMinor|description#n`, for example `TFSA|CAD|2025-02-15|50000|Deposit from SAMPLE BANK#2`. `n` counts identical keys within the file, from 1, in file order, so it runs per (account, currency). `activity_type`, `account_type` and `currency` are trimmed, and the description has its whitespace collapsed to single spaces.

**Why:** the export is cumulative and prints no row ids. Content keys let the ledger store a row from a re-dropped, longer export once (AlreadyKnown). The counter keeps two identical deposits on one day as two rows, and gives them the same ids again in the next export. Currency is in the key, so moving a USD row ahead of a CAD row with the same date, amount and description doesn't change either id. Collapsing whitespace means re-spacing a description keeps its id. A reworded description still gets a new id (see `docs/debugging/staging/wsactivities.md`). If the real export has a time column, it should join the key.

## Wealthsimple activities statements carry no proof

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

The parser declares `ProofNone` and leaves Opening and Closing nil. The TFSA and RRSP wallets open at 0, since the export starts with the accounts.

**Why:** the export prints no balances, and the wallets hold net contributed cash rather than market value, so there is nothing to reconcile against.

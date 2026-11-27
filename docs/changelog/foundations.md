# Foundations

`internal/money`, `internal/pdftext`, `internal/proc`.

## Money is integer minor units

*Where:* `internal/money` · *Updated:* 2026-11-26

Every amount in finex is a `money.Minor`, an `int64` count of the currency's smallest unit (cents, sen, yen). The currency's decimal places are not stored in the value. Callers pass them to `Parse` and `Format` and get them from `money.Decimals`.

**Why:** Floats cannot hold 0.10 exactly, and the balance proofs in reconciliation compare sums for exact equality. Integer arithmetic makes those sums exact. Storing the decimals with each amount was rejected: the currency already lives on the wallet, and a bare `int64` stays easy to sum, sort and store in SQLite.

## Parsing accepts statement formatting and extra zero decimals

*Where:* `internal/money` · *Updated:* 2026-11-26

`Parse` ignores spaces, `$` and `,`, accepts one leading `-`, and requires digits with at most one `.`. So `$1,234.56`, `-$41.27` and `- $5.00` are all valid. Fewer decimals than the currency has are padded (`1.5` is 150 for two decimals). More decimals are accepted only when every extra digit is a zero, so `1000.00` parses as 1000 yen but `12.345` is rejected for a two-decimal currency. The value is built digit by digit in `int64`, and an amount too large for `int64` is an error.

**Why:** Statements print amounts in several styles, and some print yen with `.00`. Rounding `12.345` would silently change an amount, so non-zero extra digits are an error and the statement parser has to decide what that means. Building the value from digits keeps floats off the money path entirely.

## Currency decimals table

*Where:* `internal/money` · *Updated:* 2026-11-26

`money.Decimals` is a fixed table: `CAD`, `USD`, `MYR` and `IDR` have 2 decimals, `JPY` has 0. Any other code returns `ok=false`.

**Why:** These are the currencies of the wallets finex handles. An unknown currency is refused instead of defaulting to 2 decimals, because a wrong guess would put every amount off by a factor of 100.

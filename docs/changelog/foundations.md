# Foundations

`internal/money`, `internal/pdftext`, `internal/proc`.

## Money is integer minor units

*Where:* `internal/money` · *Updated:* 2026-11-26

Every amount in finex is a `money.Minor`, an `int64` count of the currency's smallest unit (cents, sen, yen). The currency's decimal places are not stored in the value. Callers pass them to `Parse` and `Format` and get them from `money.Decimals`.

**Why:** Floats cannot hold 0.10 exactly, and the balance proofs in reconciliation compare sums for exact equality. Integer arithmetic makes those sums exact. Storing the decimals with each amount was rejected: the currency already lives on the wallet, and a bare `int64` stays easy to sum, sort and store in SQLite.

## Parsing accepts statement formatting and extra zero decimals

*Where:* `internal/money` · *Updated:* 2026-11-26

`Parse` ignores spaces, `$` and `,`, accepts one leading `-`, and requires digits with at most one `.`. So `$1,234.56`, `-$27.94` and `- $5.00` are all valid. Fewer decimals than the currency has are padded (`1.5` is 150 for two decimals). More decimals are accepted only when every extra digit is a zero, so `1000.00` parses as 1000 yen but `12.345` is rejected for a two-decimal currency. The value is built digit by digit in `int64`, and an amount too large for `int64` is an error.

**Why:** Statements print amounts in several styles, and some print yen with `.00`. Rounding `12.345` would silently change an amount, so non-zero extra digits are an error and the statement parser has to decide what that means. Building the value from digits keeps floats off the money path entirely.

## Currency decimals table

*Where:* `internal/money` · *Updated:* 2026-11-26

`money.Decimals` is a fixed table: `CAD`, `USD`, `MYR`, `SGD`, `EUR`, `GBP`, `AUD`, `NZD`, `HKD`, `CHF`, `CNY`, `THB`, `IDR` and `PHP` have 2 decimals; `JPY`, `KRW` and `VND` have 0. Any other code returns `ok=false`.

**Why:** These are the currencies of the wallets finex handles plus the ones card statements show as foreign amounts. An unknown currency is refused instead of defaulting to 2 decimals, because a wrong guess would put every amount off by a factor of 100.

## pdftotext is located in a fixed order and run with fixed arguments

*Where:* `internal/pdftext` · *Updated:* 2026-11-26

`pdftext.Find` looks for the executable in this order: the path in the `FINEX_PDFTOTEXT` environment variable, then `bin\pdftotext.exe` next to the app, then `PATH`. If `FINEX_PDFTOTEXT` is set but the file is missing, `Find` fails and does not fall through to the next place. `pdftext.Extract` writes the PDF bytes to a temporary `.pdf` file, deletes it afterwards, and runs `pdftotext -enc UTF-8 -eol unix <mode> <file> -`. A non-zero exit becomes an error carrying the tool's stderr.

**Why:** The environment variable lets tests and developers point at any copy, while the bundled copy is what a user's install has. A variable that points nowhere is a mistake, and quietly using another copy could change the text the parsers see. Text goes to stdout (`-`) so no output file has to be managed. The input is a temporary file because the tool reads a path, not stdin.

## proc hides child console windows

*Where:* `internal/proc` · *Updated:* 2026-11-26

`proc.Hide(cmd)` sets `CREATE_NO_WINDOW` on Windows when the app has no console of its own (the desktop app), so running `pdftotext` doesn't flash a black window. When there is a console, the command is left alone. On other systems it does nothing. The code is copied from vid-to-gif.

**Why:** The desktop app runs without a console, and every child process would otherwise open a window. The same package already works in vid-to-gif, so it is reused unchanged.

## The debug log never holds statement data

*Where:* `internal/debuglog` · *Updated:* 2026-11-27

The debug log is off by default and writes `finex-YYYYMMDD-HHMMSS.log` in the logs folder, created on the first line; the 4 newest old files are kept. `Log.Printf` keeps the format string as written and passes `int` and `bool` arguments through, so counts and indexes stay readable. Every other argument (strings, errors, `int64`, `money.Minor`, `time.Time`) goes through `fmt.Sprint` and `Redact`. `Redact` replaces each double-quoted segment with `"…"` and each number, with its sign or `$` prefix, with `#`. ISO dates `YYYY-MM-DD` stay. So `file "Visa 4321.pdf": row 47.30` is logged as `file "…": row #`. Callers pass error values, parser IDs, statement indexes and counts; descriptions, account matches, file names and wallet names are never passed.

**Why:** The log can leave the user's machine in a bug report, and amounts, account numbers and descriptions are the data to protect. finex has no URLs, so vid-to-gif's URL rules do not apply. Redaction follows the argument type because amounts are numbers: an `int64` or `money.Minor` is dropped no matter where it is formatted, while an `int` count is safe to show. Quoted text and digits inside error messages are scrubbed as well, since errors often embed file names and amounts.

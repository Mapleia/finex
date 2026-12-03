# Foundations

`internal/money`, `internal/pdftext`, `internal/proc`.

## Money is integer minor units

*Where:* `internal/money` · *Updated:* 2026-11-30

Every amount in finex is a `money.Minor`, an `int64` count of the currency's smallest unit (cents, sen, yen). The currency's decimal places are not stored in the value. Callers pass them to `Parse` and `Format` and get them from `money.DecimalsOf`.

**Why:** Floats cannot hold 0.10 exactly, and the balance proofs in reconciliation compare sums for exact equality. Integer arithmetic makes those sums exact. Storing the decimals with each amount was rejected: the currency already lives on the wallet, and a bare `int64` stays easy to sum, sort and store in SQLite.

## Parsing accepts statement formatting and extra zero decimals

*Where:* `internal/money` · *Updated:* 2026-11-26

`Parse` ignores spaces, `$` and `,`, accepts one leading `-`, and requires digits with at most one `.`. So `$1,234.56`, `-$27.94` and `- $5.00` are all valid. Fewer decimals than the currency has are padded (`1.5` is 150 for two decimals). More decimals are accepted only when every extra digit is a zero, so `1000.00` parses as 1000 yen but `12.345` is rejected for a two-decimal currency. The value is built digit by digit in `int64`, and an amount too large for `int64` is an error.

**Why:** Statements print amounts in several styles, and some print yen with `.00`. Rounding `12.345` would silently change an amount, so non-zero extra digits are an error and the statement parser has to decide what that means. Building the value from digits keeps floats off the money path entirely.

## Currency decimals table

*Where:* `internal/money` · *Updated:* 2026-11-30

`money.DecimalsOf` reads a fixed table: `CAD`, `USD`, `MYR`, `SGD`, `EUR`, `GBP`, `AUD`, `NZD`, `HKD`, `CHF`, `CNY`, `THB`, `IDR` and `PHP` have 2 decimals; `JPY`, `KRW` and `VND` have 0. Any other code returns an error naming it (`unsupported currency "XYZ"`). Callers that fall back on an unknown code (reconcile uses 2 decimals; the ledger's conflict message prints with the returned 0) ignore that error on purpose.

**Why:** These are the currencies of the wallets finex handles plus the ones card statements show as foreign amounts. An unknown currency is refused instead of defaulting to 2 decimals, because a wrong guess would put every amount off by a factor of 100.

## pdftotext is located in a fixed order and run with fixed arguments

*Where:* `internal/pdftext` · *Updated:* 2026-12-03

`pdftext.Find` looks for the executable in this order: the path in the `FINEX_PDFTOTEXT` environment variable, then `bin\pdftotext.exe` next to the app, then `PATH`. If `FINEX_PDFTOTEXT` is set but the file is missing, `Find` fails and does not fall through to the next place. `pdftext.Extract` writes the PDF bytes to a temporary `.pdf` file, deletes it afterwards, and runs `pdftotext -enc UTF-8 -eol unix <mode> <file> -`. A non-zero exit becomes an error carrying the tool's stderr, except a refusal to read a PDF whose permissions forbid copying text (`Copying of text from this document is not allowed`): that becomes a `*CopyProtectedError`, whose message tells the user to download the statement again or save it with copying allowed, and whose `Output` keeps the tool's message. It runs under the caller's context (`exec.CommandContext`), so a timeout or the app closing kills it.

**Why:** The environment variable lets tests and developers point at any copy, while the bundled copy is what a user's install has. A variable that points nowhere is a mistake, and quietly using another copy could change the text the parsers see. Text goes to stdout (`-`) so no output file has to be managed. The input is a temporary file because the tool reads a path, not stdin. pdftotext's refusal names a PDF permission the user has never heard of; the sentence says what to do instead. The debug log records an error by type only, so `*pdftext.CopyProtectedError` there identifies the case.

## proc hides child console windows

*Where:* `internal/proc` · *Updated:* 2026-11-26

`proc.Hide(cmd)` sets `CREATE_NO_WINDOW` on Windows when the app has no console of its own (the desktop app), so running `pdftotext` doesn't flash a black window. When there is a console, the command is left alone. On other systems it does nothing. The code is copied from vid-to-gif.

**Why:** The desktop app runs without a console, and every child process would otherwise open a window. The same package already works in vid-to-gif, so it is reused unchanged.

## The debug log never holds statement data

*Where:* `internal/debuglog` · *Updated:* 2026-11-27

The debug log is off by default and writes `finex-YYYYMMDD-HHMMSS.log` in the logs folder, created on the first line; the 4 newest old files are kept. `Log.Printf` keeps the format string, a program constant, as written. Arguments are an allow-list: a value wrapped in `debuglog.Safe` (a step name, parser ID, statement index or count) is written as is; an error is written as its Go type only (`*fs.PathError`), never its message; every other argument is written as `…`. Only text and numbers can be marked Safe (the generic constraint rejects errors and composites at compile time); never pass error text or file paths to `Safe`; the format string is a program constant. So `Printf("read %s: %v, %d rows", Safe("rbc-visa"), err, Safe(3))` logs `read rbc-visa: *fs.PathError, 3 rows`.

**Why:** The log can leave the user's machine in a bug report, and amounts, account numbers, descriptions and file names are the data to protect. Pattern-based redaction misses unquoted text: an `os.ReadFile` error carries the full path, with the Windows user name and the statement's file name, and a description passed as a plain string has no digits or quotes to catch. An allow-list fails safe: a value nobody marked is masked, and the cost is less detail, fixed by wrapping more program-chosen values in `Safe`. finex has no URLs, so vid-to-gif's URL rules do not apply.

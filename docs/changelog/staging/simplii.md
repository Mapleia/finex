## One Simplii parser reads chequing and savings statements

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

`simplii.Parser()` (ID `simplii-bank-pdf`, kinds chequing and savings, proof running balance) reads the `-raw` text. The account kind comes from the first non-empty line, compared case-insensitively by prefix: `your no fee chequing account` is chequing, `your high interest savings account` is savings, and any other first line is a parse error. Detect says `Content` only for a file whose data starts with `%PDF-`, whose first line names one of those kinds and whose text has a `statement period:` line; it never calls `pdftotext` for a non-PDF. The account is the digits after `account number:`, up to the end of the line (`IDMethod "content"`; anything else on that line is a parse error), the period is `statement period: January 1, 2024 - January 31, 2024`, and currency is always CAD. Ingest matches the statement to an account by its kind.

**Why:** Both statements share one layout, so one parser covers them; the first line is the only place they differ.

## Simplii rows take their direction from the running balance

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

The rows run from `BALANCE FORWARD <amount>` (the opening) to `closing balance <amount>` (the closing). A row starts at a line `Mon DD Mon DD description` (transaction date, effective date) and holds exactly two money tokens such as `1,250.00`, at the end of that line or on token-only lines after it; any other count is a parse error. The parser tries each row as amount ±a with balance b or ±b with balance a, keeps only readings where the previous balance plus the amount gives the balance, and follows every surviving reading at once, keyed by balance. At the end only the reading that reaches the closing balance counts. None gives "rows don't follow the balances"; two readings that reach the same balance with different amounts give "rows read more than one way". Each row's `Balance` is set. A dated row before `BALANCE FORWARD` is an error. The row-date shape, the `BALANCE FORWARD` line and the `closing balance` label are assumed, and each sits in one regexp (`rowRe`, `openingRe`, `closingRe`) for checking against real files.

**Why:** `-raw` prints the amount and the balance in either order, so token order cannot give the sign. The running balance does, and it checks every row. A row can read two ways on its own (opening 300.00 with tokens 100.00 and 200.00), so later rows and the closing balance decide; a statement that still reads two ways is refused rather than guessed.

## Simplii rows have no SourceID

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

Simplii prints no transaction id, so every row's `SourceID` is empty and the ledger keys rows by (statement, position).

**Why:** Simplii statements do not overlap, so position within the file is a stable key.

## Simplii page headers are skipped

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

Lines between `BALANCE FORWARD` and `closing balance` that are neither a dated row start nor token-only lines after a row are skipped: page headers, `Page 1 of 2`, a repeated period line, column titles and labelled totals. If a description wraps, its second line is dropped too, so the description is only the text on the dated line.

**Why:** A multi-page statement repeats its header between rows. Skipping unknown lines is safe because a dropped row breaks the running-balance chain and fails the parse. A wrapped line can't be told apart from a page header, so pulling wrapped lines into the description would pull headers in as well.

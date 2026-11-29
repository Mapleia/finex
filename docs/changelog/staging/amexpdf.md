## Amex PDF reads pdftotext's -table text

*Where:* `internal/parsers/amexpdf` · *Updated:* 2026-11-28

The Amex PDF parser (`amex-pdf`) reads only `f.Text("-table")`. Each row is one line: transaction date, posted date, description and amount, separated by two or more spaces (`Apr 20  Apr 21  SAMPLE COFFEE  4.50`). Detect returns Content when the file starts with `%PDF-` and its text has `American Express`, `Previous Balance $x` and `New Balance $x`; it never claims a file by name, since the name is only the closing date (`2023-05-13.pdf`). The period (`Apr 14, 2023 to May 13, 2023`) gives From and To; a row's year is the closing year, minus one when its month is after the closing month. The account is the digits after the masked number (`XXXX XXXXXX 99999`), read as `IDMethod "content"`, or `""` when none is printed. The labels, the period shape, the account mask and the foreign line are assumed until checked against real files; each is one regexp at the top of `amexpdf.go`.

**Why:** `-raw` prints descriptions and amounts as separate blocks, so rows can't be paired back up. `-table` keeps each row on one line.

## Amex PDF signs, rows and foreign amounts

*Where:* `internal/parsers/amexpdf` · *Updated:* 2026-11-28

Amex prints charges positive and payments negative, so the parser negates every row and both balances into wallet sign (an owed balance is negative). A line that starts with two dates must end in a readable amount (`-?1,234.56`), or the statement is an error. Every other line is skipped; a row hidden that way fails the statement proof. A balance, period or masked account number printed twice with different values is an error; spacing differences between pages don't count. A line `[-]<amount> <CUR> @ <rate>` right after a row fills that row's ForeignAmount (the magnitude; a refund's minus is dropped), ForeignCurrency and Rate; rows without one leave them empty. A currency `money` doesn't know is an error.

**Why:** the PDF prints no reference, so rows have no SourceID and the ledger keys them by (statement, position). Amex statements don't overlap, and every Amex PDF month is read from this parser, so statements chain month to month from the oldest (Apr 14 – May 13, 2023, opening $0.00).

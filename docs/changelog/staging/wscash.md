## Wealthsimple Cash PDF parser

*Where:* `internal/parsers/wscash` · *Updated:* 2026-11-28

`wscash.Parser()` (ID `wealthsimple-cash-pdf`) reads Wealthsimple Cash monthly statements from `pdftotext -raw` text as one CAD chequing statement with a running balance on every row (`ProofRunning`). The period is `Mon D - Mon D, YYYY`; the start takes the closing year, minus one when its month is after the closing month, so `Dec 15 - Jan 14, 2024` starts on 2023-12-15. The first `<MON D> BALANCE $x` line is the opening balance and the last is the closing. Rows are `YYYY-MM-DD <description> [-]$amount $balance`, signed as printed. Rows carry no SourceID. Detect returns None for data that does not start with `%PDF-`, without running `pdftotext`.

**Why:** the format prints no transaction ids, so the ledger keys rows by position. A missing period, fewer than two BALANCE lines or a row with no amount and balance is an error, so an unknown layout is refused, not guessed.

## Wealthsimple Cash account comes from the file name only

*Where:* `internal/parsers/wscash` · *Updated:* 2026-11-28

The account id is read from the file name `Chequing-monthly-statement-<accountId>CAD-YYYY-MM-v_<n>.pdf`, with `IDMethod "filename"`. A file name naming a currency other than CAD is an error, since the parser knows only CAD statements. A file with any other name gets `Account ""` and `IDMethod ""`, and the user picks the account.

**Why:** the statement text has no account id the parser relies on, and the download's file name carries it.

## Wealthsimple Cash wrapped descriptions

*Where:* `internal/parsers/wscash` · *Updated:* 2026-11-28

A description can wrap onto following lines; the amount and balance then end the last of them, usually on a line of their own. The parser joins the lines with one space. A new dated row or a BALANCE line before the row's amount and balance is an error.

**Why:** joining keeps descriptions such as `Sample transfer to account 66 (executed at 2024-01-10)` whole. Erroring on an unclosed row stops two rows from merging into one.

## Wealthsimple Cash drops U+FFFD from descriptions

*Where:* `internal/parsers/wscash` · *Updated:* 2026-11-28

pdftotext prints some glyphs, such as the ® in `Interac e-Transfer®`, as U+FFFD. The parser removes every U+FFFD from descriptions and collapses runs of spaces. Other non-ASCII text is kept, and the regexps never assume ASCII in descriptions. A row whose description is empty after cleaning is an error.

**Why:** category rules and the Spendee note match on description text. A stray replacement character would make `Interac e-Transfer` rules miss and would show up in Spendee.

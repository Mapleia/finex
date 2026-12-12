# Parsers debugging notes

## A real Wise file yields zero statements

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-30

**Symptom:** one real Wise CSV parses to no statements and no error.
**Cause:** not a parser fault. The file is the export of a balance that was never used: the 23-column header alone, with no BOM and no line ending. Zero statements is the intended result. The other real files (USD, CAD, JPY, two MYR) each parse to one statement holding every row; JPY's zero decimals parse correctly. The two MYR files are byte-identical exports with different end dates in the name.
**Fix:** `TestRealStatements` now expects zero statements only from a header-only file and uses `parsertest.MustParse` with a row-count check for the rest, so a file with rows that yields nothing fails. Guarded by `TestEmptyBalanceYieldsNoStatement` and `TestHeaderOnlyWithoutBOMOrNewline`.
**If it comes back:** count the file's CSV records (header plus rows) and compare the header names with the parser's required columns.

## RBC QBO not detected: no `<FI><ORG>`

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-29

**Symptom:** a real RBC chequing `.qbo` drop is unsupported; `TestRealStatements` reports `detect 0, want Content`.
**Cause:** real RBC files carry no `<FI>` block. They name the bank only as `<SONRS><INTU.BID>00015`.
**Fix:** Detect matches `SONRS/INTU.BID` against `rbcBankID`. Guarded by the `other bank`, `no bank id` and `bank id elsewhere` cases in `TestDetect`.
**If it comes back:** list the file's tag names (never values) and check where the bank id sits now.

## RBC QBO refused: "the balance is as of ... download through today"

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-29

**Symptom:** dropping an RBC chequing `.qbo` fails with `rbcqbo: the balance is as of <date> but the file ends <date>; download through today`.
**Cause:** `<LEDGERBAL><BALAMT>` is the balance on `DTASOF`, the download date. RBC sets `DTEND` to the newest row's date (seen on one real file, where `DTASOF` was two days later), so the parser accepts a `DTASOF` up to `maxAsOfGap` days after `DTEND`. A `DTASOF` before `DTEND` or later than that means a past-range download, whose balance does not match its rows.
**Fix:** download a range that ends today. Guarded by `TestBalanceAfterEnd` and the `past range` case in `TestParseErrors`.
**If it comes back on a fresh download:** compare the first eight digits of `DTEND`, `LEDGERBAL/DTASOF` and the newest `DTPOSTED`.

## RBC QBO text is UTF-8 despite CHARSET 1252

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-29

The one real file seen declares `CHARSET:1252`, but its only non-ASCII bytes (in one `MEMO`) are valid UTF-8, so the parser passes text through undecoded.

## RBC Visa import fails with "row ... starts before row ... has an amount"

*Where:* `internal/parsers/rbcvisa` · *Updated:* 2026-11-28

**Symptom:** A real RBC Visa PDF fails to parse with `rbcvisa: row "<next dated row>" starts before row "<payment description> -$<amount>" has an amount`.
**Cause:** Some statements print a payment's amount at the end of its dated line (`MMM DD MMM DD description -$N`) with no amount line of its own. `rowRe` took the whole rest as the description and `amountRe` only matches an amount alone on a line, so the row stayed open until the next dated row.
**Fix:** `inlineRe` splits a trailing ` $N` or ` -$N` off the dated line's description and closes the row, with the same sign flip as an amount line. A reference or FX line right after it still attaches to it. Guarded by `TestParseInlineAmount` (`testdata/inline.txt`).
**If it comes back:** run pdftotext `-raw` on the statement and check the shape of the line after the dated row. A new layout probably puts the amount somewhere `rows` doesn't look.

## Simplii Visa row refused: credits in this section have not been seen (open)

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

**Symptom:** parsing a Simplii Visa PDF fails with `row "..." has an amount this parser cannot read; credits in this section have not been seen`.
**Cause:** the row's amount is not a plain positive number. The likely case is a refund or credit printed with `-`, `CR` or parentheses, a form no sample has shown yet.
**Fix:** none yet. Read the file's `-raw` text locally and note the printed form (shape only, no values). Ask the user before accepting it. Then extend `rowAmountRe` in `simpliivisa.go` to read that form with the sign it means, and add a synthetic fixture row in that form.
**If it comes back:** compare the row against `rowAmountRe`; a statement whose `Previous balance` + rows misses `New balance` after the change means the sign is wrong.

## A real Simplii Visa PDF is not detected and does not parse

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-29

**Symptom:** `TestRealStatements` reports `detect 0, want Content` and `parse failed` for a real Simplii Visa statement.
**Cause:** three of the layout details assumed before any real file was seen were wrong. The masked card number does not start with `4500`, so `cardRe` found no account and `Detect` refused the file. The summary prints the closing balance as `New balance = $x`, which the `$x.xx` check refused. Some charges print their two dates alone on a line and put the description and amount on the next line, and those rows would have been skipped.
**Fix:** `cardRe` takes any four leading digits. `closingRe` allows `= ` after the label and checks that every `New balance` line agrees. `rowRe` accepts a dates-only line, and `rows` joins it with the next line. Guarded by `TestParseRealShape` (`testdata/real-shape.txt`, synthetic values in the real layout) and by the new `TestParseErrors` cases.
**If it comes back:** run pdftotext `-raw` on the statement and compare its card line, balance lines and charge rows against `cardRe`, `closingRe` and `rowRe`.


## A reworded Wealthsimple activities row is stored twice

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

**Symptom:** after re-dropping a newer activities export, a TFSA or RRSP wallet holds one money movement twice.

**Cause:** the export has no row ids, so the SourceID is built from the row's content: `account|currency|date|amountMinor|description#n`. If Wealthsimple rewords an old row's description, the re-drop gives it a new SourceID and the ledger stores it as a new row. The parser collapses runs of whitespace and trims the description first, so re-spacing alone keeps the id. The format is `ProofNone`, so no balance check catches the extra row.

**Check:** compare two real exports taken some time apart. Confirm that old rows keep their description text, and see whether the file has a time or id column that should join or replace the key.

## Wealthsimple Cash/Chequing PDF: "parse failed", "does not reconcile" or not detected

*Where:* `internal/parsers/wscash` · *Updated:* 2026-12-03

**Symptom:** real statements fail with `want an opening and a closing BALANCE line` or `parse failed`; one parses but `does not reconcile`; from 2025-04 `TestRealStatements` reports `detect 1, want Content`.
**Cause:** two things. First, `pdftotext -raw` breaks lines inside numbers on some pages: an amount, a balance or a row date is split after a `1` and finished on the next line, so rows either fail or are dropped (the one that reconciled wrongly lost a row this way), and from 2025-04 `-raw` puts the first BALANCE label on the summary's heading line. Second, the layout changed over time: a POSTED DATE column from 2024-04, an `Account number:` line from 2024-08, `(CAD)` instead of `($CAD)` and no sub-heading under the summary from 2024-10, and the title `Wealthsimple Chequing monthly statement` from 2025-04, which detection did not know.
**Fix:** the parser reads `-table`, which keeps each row, and the two balances, on whole lines. `titleRe` accepts Cash or Chequing; `rowRe` takes an optional posted date; the balances are the two amounts on the line under the two BALANCE labels; a wrapped description is the indented lines under its row. Guarded by the fixtures `jan`, `decjan`, `apr` and `chequing` (`.table.txt`), `TestParsePostedDate`, `TestParseChequing` and `TestDetect`. `TestRealStatements` now also chains each run of back-to-back months.
**If it comes back:** run `pdftotext -table -enc UTF-8` on the file and compare the shapes of the title, the BALANCE labels and a row (never copy values). If the error says the PDF doesn't allow copying its text (`*pdftext.CopyProtectedError`), the PDF is encrypted with copying off (`pdfinfo` shows `copy:no`) and the pinned pdftotext refuses it; download the statement again.

## Amex PDF rows dropped: "does not reconcile" on a real statement

*Where:* `internal/parsers/amexpdf` · *Updated:* 2026-12-01

**Symptom:** `TestRealStatements` reports `<file>: does not reconcile` for a statement that parses without error. A foreign line may also come out without foreign fields.
**Cause:** on some pages pdftotext `-table` pads the month and day apart (`Oct   14`), and puts two spaces between a foreign line's currency name and its amount. `rowRe` and `fxRe` needed single spaces, so those rows and lines were skipped without an error and the proof was short.
**Fix:** both regexps accept one or more spaces there. Guarded by `TestParseWideSpacing`. The real-statement chain check now runs per run of back-to-back statements, since the sample folder may skip months.
**If it comes back:** print only the shape of the unmatched lines (letters as `a`/`A`, digits as `9`) between the first and last row; look for a line that starts like a date but matches no regexp.

## Amex PDF real statement: "parse failed"

*Where:* `internal/parsers/amexpdf` · *Updated:* 2026-11-29

**Symptom:** `TestRealStatements` reports `<file>: parse failed` on a real Amex PDF, while Detect still returns Content.
**Cause:** the real `-table` text has no `<date> to <date>` period line. The period is the `Opening Date` and `Closing Date` pair, printed side by side in every page header. The masked account reads `XXXX XXXXX1 99999` (one visible digit, and a wider gap after `XXXX` on some pages). The foreign line spells the currency name before the amount (`UNITED STATES DOLLAR 115.00 @ 1.3633`) instead of a code after it.
**Fix:** `periodRe`, `accountRe` and `fxRe` match those shapes, and `currencyNames` maps the name to a code. Guarded by the fixtures in `testdata/`, `TestParseMay`, and the `period with to` and `unknown currency` cases in `TestParseErrors`.
**If it comes back:** run pdftotext 4.06 `-table` on the file locally. Compare only the shapes of the page header and of the line under a foreign row.

## RBC Visa 2025 statements fail with "no STATEMENT FROM ... TO ... line"

*Where:* `internal/parsers/rbcvisa` · *Updated:* 2026-12-12

**Symptom:** some 2025 RBC Visa PDFs fail with `rbcvisa: no STATEMENT FROM ... TO ... line`; once that is fixed, one fails with `rbcvisa: no PREVIOUS ACCOUNT BALANCE line`.
**Cause:**
- From 2025 RBC prints a day below 10 without a leading zero (`TO MAR 4, 2025`), and the period pattern required two digits. Statements ending on a two-digit day were unaffected.
- In one layout, `-raw` text puts a sidebar heading after the opening balance on the same line (`PREVIOUS ACCOUNT BALANCE $x IMPORTANT INFORMATION`), and the balance patterns required the amount to end the line.

**Fix:** the period's days take one or two digits, and both balance patterns allow text after the amount. Guarded by `TestParseOneDigitDay` and `TestParseBalanceWithSidebar`. Row dates still print two-digit days.
**If it comes back:** grep the `-raw` text for `STATEMENT FROM`, `PREVIOUS ACCOUNT BALANCE` and `NEW BALANCE`, masking digits, and compare them with the patterns in `rbcvisa.go`.

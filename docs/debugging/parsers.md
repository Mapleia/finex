# Parsers debugging notes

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


## A reworded Wealthsimple activities row is stored twice

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

**Symptom:** after re-dropping a newer activities export, a TFSA or RRSP wallet holds one money movement twice.

**Cause:** the export has no row ids, so the SourceID is built from the row's content: `account|currency|date|amountMinor|description#n`. If Wealthsimple rewords an old row's description, the re-drop gives it a new SourceID and the ledger stores it as a new row. The parser collapses runs of whitespace and trims the description first, so re-spacing alone keeps the id. The format is `ProofNone`, so no balance check catches the extra row.

**Check:** compare two real exports taken some time apart. Confirm that old rows keep their description text, and see whether the file has a time or id column that should join or replace the key.

## Amex PDF real statement: "parse failed"

*Where:* `internal/parsers/amexpdf` · *Updated:* 2026-11-29

**Symptom:** `TestRealStatements` reports `<file>: parse failed` on a real Amex PDF, while Detect still returns Content.
**Cause:** the real `-table` text has no `<date> to <date>` period line. The period is the `Opening Date` and `Closing Date` pair, printed side by side in every page header. The masked account reads `XXXX XXXXX1 99999` (one visible digit, and a wider gap after `XXXX` on some pages). The foreign line spells the currency name before the amount (`UNITED STATES DOLLAR 115.00 @ 1.3633`) instead of a code after it.
**Fix:** `periodRe`, `accountRe` and `fxRe` match those shapes, and `currencyNames` maps the name to a code. Guarded by the fixtures in `testdata/`, `TestParseMay`, and the `period with to` and `unknown currency` cases in `TestParseErrors`.
**If it comes back:** run pdftotext 4.06 `-table` on the file locally. Compare only the shapes of the page header and of the line under a foreign row.

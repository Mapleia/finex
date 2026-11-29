# Parsers debugging notes

## RBC QBO refused: "the balance is as of ... download through today"

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

**Symptom:** dropping an RBC chequing `.qbo` fails with `rbcqbo: the balance is as of <date> but the file ends <date>; download through today`.
**Cause:** the file covers a past range. `<LEDGERBAL><BALAMT>` is the balance on the download date (`DTASOF`), not at `DTEND`, so it cannot serve as that range's closing balance.
**Fix:** download a range that ends today. Guarded by the `past range` case in `TestParseErrors`.
**If it comes back on a file that does end today:** compare the first eight digits of `DTEND` and `LEDGERBAL/DTASOF`. RBC may stamp one in a different time zone or a day later.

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

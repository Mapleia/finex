# Parsers debugging notes

## RBC Visa import fails with "row ... starts before row ... has an amount"

*Where:* `internal/parsers/rbcvisa` · *Updated:* 2026-11-28

**Symptom:** A real RBC Visa PDF fails to parse with `rbcvisa: row "<next dated row>" starts before row "<payment description> -$<amount>" has an amount`.
**Cause:** Some statements print a payment's amount at the end of its dated line (`MMM DD MMM DD description -$N`) with no amount line of its own. `rowRe` took the whole rest as the description and `amountRe` only matches an amount alone on a line, so the row stayed open until the next dated row.
**Fix:** `inlineRe` splits a trailing ` $N` or ` -$N` off the dated line's description and closes the row, with the same sign flip as an amount line. A reference or FX line right after it still attaches to it. Guarded by `TestParseInlineAmount` (`testdata/inline.txt`).
**If it comes back:** run pdftotext `-raw` on the statement and check the shape of the line after the dated row. A new layout probably puts the amount somewhere `rows` doesn't look.

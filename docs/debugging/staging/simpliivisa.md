## Simplii Visa row refused: credits in this section have not been seen (open)

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

**Symptom:** parsing a Simplii Visa PDF fails with `row "..." has an amount this parser cannot read; credits in this section have not been seen`.
**Cause:** the row's amount is not a plain positive number. The likely case is a refund or credit printed with `-`, `CR` or parentheses, a form no sample has shown yet.
**Fix:** none yet. Read the file's `-raw` text locally and note the printed form (shape only, no values). Ask the user before accepting it. Then extend `rowAmountRe` in `simpliivisa.go` to read that form with the sign it means, and add a synthetic fixture row in that form.
**If it comes back:** compare the row against `rowAmountRe`; a statement whose `Previous balance` + rows misses `New balance` after the change means the sign is wrong.

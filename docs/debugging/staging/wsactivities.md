## A reworded Wealthsimple activities row is stored twice

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

**Symptom:** after re-dropping a newer activities export, a TFSA or RRSP wallet holds one money movement twice.

**Cause:** the export has no row ids, so the SourceID is built from the row's content: `account|currency|date|amountMinor|description#n`. If Wealthsimple rewords an old row's description, the re-drop gives it a new SourceID and the ledger stores it as a new row. The parser collapses runs of whitespace and trims the description first, so re-spacing alone keeps the id. The format is `ProofNone`, so no balance check catches the extra row.

**Check:** compare two real exports taken some time apart. Confirm that old rows keep their description text, and see whether the file has a time or id column that should join or replace the key.

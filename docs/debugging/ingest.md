# Ingest

## A statement shows no rows and is off by its net change

*Where:* `internal/ingest/ingest.go` (`samePeriod`) · *Updated:* 2026-12-15

**Symptom:** a wallet holds two statements with the same period, often with the same file name. One has all the rows; the other has none and is off by the period's net change.
**Cause:** the statement was downloaded twice and the copies differ in bytes, so the SHA check saw two files. Every row of the second copy had a `SourceID` the account already stored, so `ledger.Ingest` counted each as already known and stored the statement with no rows of its own. `reimported` compares only rows without a `SourceID`, so it let the file through.
**Fix:** `samePeriod` refuses a statement whose period is stored and whose rows are all known; `TestPrepareRefusesSamePeriodWithKnownRows` guards it. In a ledger that already holds such a pair, use Remove on the statement with 0 rows; `TestRemoveFile` in `internal/appcore` checks that the other copy stays whole.
**If it comes back:** compare the two statements' From and To (a parser that reads them differently, or a period typed by hand, gets past the check), then look for a row whose `SourceID` or details differ between the copies.

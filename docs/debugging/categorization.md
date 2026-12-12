# Categorization debugging notes

## Apply with paired rows ticked fails with a "paired" error (open)

*Where:* `internal/appcore/categorize.go`, `internal/categorize` · *Updated:* 2026-12-12

**Symptom:** on Categorize, picking an Amex Cobalt queue row ("PAYMENT RECEIVED - THANK YOU", 2024-12-10) fills a search that also lists paired payments. With "Only uncategorized" off and paired rows ticked, Apply failed with an error about the row being paired. The debug log shows two failed `apply` calls (`*errors.errorString`); the exact text wasn't kept.
**Ruled out**, on a copy of the live ledger, WAL included:
- automatic pairing and the rules leave the row alone;
- the wallet Edit's "A transfer pairing sets this row's category" refusal can't fire;
- Apply to all 44 matches, paired ones included, saved with `Transfer`, with `Gifts` and with a label only.

**Fix (the underlying gap):** paired rows can no longer be ticked, and Apply refuses them ("Paired rows can't be ticked" in `docs/changelog/categorization.md`). That avoids the failing path. Guarded by `TestPairedRowsCannotBeApplied` and the page test "a paired row is never ticked…".
**If it comes back:** record the exact toast text, and turn on the debug log, which keeps only the error type. Search the code for the message. The only "paired" messages are in `internal/ledger/pairs.go`, `internal/ledger/mirror.go` and `appcore.refuseReset`.

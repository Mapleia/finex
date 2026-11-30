# Transfers

## A Wise conversion stays unpaired when its other side arrives after an amount pair

*Where:* `internal/pairing/pairing.go` (`idPairs`, `Auto`) · *Updated:* 2026-11-30

**Symptom:** one Wise balance's conversion row (say -100.00 CAD) was imported with an unrelated +100.00 CAD deposit in another account a day later, and `Auto` paired them by amount. When the other balance's file brought the conversion's +73.50 USD row with the same `BALANCE-` id, `Auto` paired nothing: the conversion stayed split and the deposit was wrongly a Transfer. Imported in another order, the id pair won.
**Cause:** `idPairs` took only open rows, so a row already in an automatic amount pair never joined its id group, and the rival check in `ambiguousAutoPairs` looks only at amount candidates, so the id evidence never reopened the amount pair.
**Fix:** `idPairs` also groups rows in an automatic amount pair (both sides unexported) and returns those pairs; `Auto` drops them with `ledger.DropAutoPairs`, reloads and stores the id pairs. An amount pair with an exported or held side stays, and the id pair waits. `TestIDPairBeatsAmountPairInAnyOrder` imports the two sides and the deposit in all six orders; `TestIDPairLeavesExportedAmountPair` covers the exported case.
**If it comes back:** check that the format's parser sets `statement.Parser.SharedIDs`, that `appcore.New` passes that parser ID to `pairing.Auto`, and that both rows are within `ledger.PairWindow`.

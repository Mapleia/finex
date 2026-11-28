# Reconciliation

## A statement is checked by the proof its format supports

*Where:* `internal/reconcile` · *Updated:* 2026-11-26

`reconcile.Check(statement, proof)` returns one plain sentence per problem, or nil when the statement adds up. What it tests depends on the parser's `Proof` level:

- `ProofStatement`: opening + the sum of all rows = closing. A missing opening or closing is itself a problem. The sentence names both figures, for example `opening 41.27 + rows -54.45 = -13.18, statement says -13.19`.
- `ProofRunning`: each row's printed balance equals the balance before it plus its amount, and the last balance equals `Closing` when there is one. A mismatch names the row's date and description. With no opening balance the first row's printed balance seeds the running balance. After a mismatch the printed balance is trusted again, so one bad row is reported once and not on every row after it. If nothing could be compared (no opening, no closing, and no row balances beyond the seed), that is reported as a problem.
- `ProofTotals`: the rows' credits equal `TotalIn` and their debits equal `TotalOut`. A missing total is a problem ("wasn't found, so it can't be checked"), not a pass.
- `ProofFinal` and `ProofNone`: nothing to test inside one statement, so the result is always nil.

Amounts in the sentences use the statement currency's decimals, and 2 when the currency is empty or unknown.

**Why:** Every proof is the same sum (opening + amounts = closing) because positive means money into the wallet, so cards and bank accounts need no special cases. Sentences are written for someone who isn't a programmer and has to decide what to do about the file. Check only reads a statement and never edits it. A statement never passes because nothing was tested: a missing balance or total is reported, because nil means "balanced".

## Statements of one account are chained by balance

*Where:* `internal/reconcile` · *Updated:* 2026-11-26

`reconcile.Chain(links)` takes one account's statements as `Link`s (period plus optional opening and closing balance), sorted by `From`. It returns a `Break` for each place where `Links[i].Opening` differs from `Links[i-1].Closing`, with the wanted and the actual figure. A pair is skipped when the periods overlap (`From` is not after the previous `To`, as with range exports such as Wise) or when either balance is missing.

**Why:** A statement can add up by itself while a whole statement is missing before it. Matching each opening to the previous closing finds that gap. Overlapping range exports can't be compared this way, and a missing balance gives nothing to compare, so neither is reported as a break.

## Accepting a red statement from the wallets overview

*Where:* `internal/appcore/wallets.go` · *Updated:* 2026-11-27

The overview lists each wallet's blockers from `export.Blockers`, grouped by statement, so a statement that has problems and also breaks the chain shows once and one Accept clears both. Clicking a reason opens the statement: its stored rows, the printed opening and closing, the opening plus the rows, and the problems. `AcceptStatement` takes the account ID, the statement ID and a note. It refuses a blank note and a statement that isn't the account's, then calls `ledger.Accept`. The detail says that rows already stored under an earlier statement are shown with that one, so the sum can differ from the printed problems.

**Why:** the page is untrusted, so a statement ID is checked against the account it was opened under. The note is the record of why a statement that doesn't add up was exported anyway.

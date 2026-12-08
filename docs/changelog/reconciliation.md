# Reconciliation

## A statement is checked by the proof its format supports

*Where:* `internal/reconcile` · *Updated:* 2026-11-28

`reconcile.Check(statement, proof)` returns one plain sentence per problem, or nil when the statement adds up. What it tests depends on the parser's `Proof` level:

- `ProofStatement`: opening + the sum of all rows = closing. A missing opening or closing is itself a problem. The sentence names both figures, for example `opening 41.27 + rows -54.45 = -13.18, statement says -13.19`.
- `ProofFinal`: run as `ProofStatement`, but a `ProofFinal` statement is not checked on its own. The format prints only the closing balance and its parser derives the opening as the closing less the rows, so the sum holds by construction and the only thing that can fail is a missing balance. With a single file of the account, the final-balance check in `export.Blockers` also passes by construction. Its real checks are the overlap with the account's other files (a row stored twice shows in the final-balance check) and the user confirming, after the import, that the Spendee wallet balance matches the balance the bank shows.
- `ProofRunning`: each row's printed balance equals the balance before it plus its amount, and the last balance equals `Closing` when there is one. A mismatch names the row's date and description. With no opening balance the first row's printed balance seeds the running balance. After a mismatch the printed balance is trusted again, so one bad row is reported once and not on every row after it. If nothing could be compared (no opening, no closing, and no row balances beyond the seed), that is reported as a problem.
- `ProofTotals`: the rows' credits equal `TotalIn` and their debits equal `TotalOut`. A missing total is a problem ("wasn't found, so it can't be checked"), not a pass.
- `ProofNone`: nothing to test inside one statement, so the result is always nil.

Amounts in the sentences use the statement currency's decimals, and 2 when the currency is empty or unknown.

**Why:** Every proof is the same sum (opening + amounts = closing) because positive means money into the wallet, so cards and bank accounts need no special cases. Sentences are written for someone who isn't a programmer and has to decide what to do about the file. Check only reads a statement and never edits it. A statement never passes because nothing was tested: a missing balance or total is reported, because nil means "balanced".

## Statements of one account are chained by balance

*Where:* `internal/reconcile` · *Updated:* 2026-11-26

`reconcile.Chain(links)` takes one account's statements as `Link`s (period plus optional opening and closing balance), sorted by `From`. It returns a `Break` for each place where `Links[i].Opening` differs from `Links[i-1].Closing`, with the wanted and the actual figure. A pair is skipped when the periods overlap (`From` is not after the previous `To`, as with range exports such as Wise) or when either balance is missing; `reconcile.Comparable(prev, cur)` is that test, so a caller can tell a pair that was checked from one that was skipped.

**Why:** A statement can add up by itself while a whole statement is missing before it. Matching each opening to the previous closing finds that gap. Overlapping range exports can't be compared this way, and a missing balance gives nothing to compare, so neither is reported as a break.

## Accepting a red statement from the wallets overview

*Where:* `internal/appcore/wallets.go` · *Updated:* 2026-11-27

The overview lists each wallet's blockers from `export.Blockers`, grouped by statement, so a statement that has problems and also breaks the chain shows once and one Accept clears both. Clicking a reason opens the statement: its stored rows, the printed opening and closing, the opening plus the rows, and the problems. `AcceptStatement` takes the account ID, the statement ID and a note. It refuses a blank note and a statement that isn't the account's, then calls `ledger.Accept`. The detail says that rows already stored under an earlier statement are shown with that one, so the sum can differ from the printed problems.

**Why:** the page is untrusted, so a statement ID is checked against the account it was opened under. The note is the record of why a statement that doesn't add up was exported anyway.

## The latest closing balance must match the stored rows

*Where:* `internal/export/export.go` · *Updated:* 2026-11-28

`export.Blockers` takes the account's statements with the latest `To` among those that print a `Closing` (all of them when several tie). For each it starts from a baseline and adds every stored row after the baseline whose posting date, or date when it has none, is on or before that `To`. The baseline is the newest accepted statement whose `To` is not after that `To`: its printed `Closing`, counting rows after its `To`, or, when it prints only an `Opening`, that opening, counting rows from its `From`. With no accepted statement the baseline is the account's opening balance (as Build computes it) and every row up to that `To` counts. A mismatch without an accept note blocks that statement, for example `2024-01-01 to 2024-02-29: rows add up to 250.00, statement closes at 150.00`. Amounts use the account currency's decimals. The check is skipped when there is no accepted baseline and no opening balance is known (Build reports that itself). A statement that is also blocked for another reason lists both reasons, so a double count is never hidden behind a chain break. It applies to every institution.

**Why:** a statement can add up by itself and the chain skips overlapping periods, so a row stored twice across overlapping downloads passes both. That happens with range exports (Wise) and with RBC QBO files whose transaction ids change between downloads. QBO also prints only a closing balance, so this is its only real proof: the stored rows must reach the balance the institution shows today. An accepted statement resets the baseline because accepting means the user has looked at what is wrong up to it (a missing month before it, or rows inside it that don't add up); measured from the first opening, that accepted gap would block every later month for good. Its printed `Closing` is the anchor, not its `Opening`, because the closing is the bank's own balance on that day and starting there leaves out the accepted statement's rows too, so a problem accepted inside the statement can't carry forward. Rows after the anchor are still summed, so a row stored twice in a later month is still caught.

## Blocker reasons are short and grouped under their statement

*Where:* `internal/export/export.go` (`Blocker`), `cmd/finex/frontend/src/wallets.ts` · *Updated:* 2026-12-08

A `Blocker` carries its statement's period and a short reason without it: `problems not accepted`, `opens away from the previous closing`, or `rows add up to X, statement closes at Y`. The Wallets list shows each blocked statement once, as `<From> to <To>: <reason>; <reason>`. `Blocker.String()` puts the period in front for `BlockedError`, which has no grouping.

**Why:** a statement with two reasons used to repeat its period and wording in one long sentence that was hard to scan. The user asked for shorter wording.

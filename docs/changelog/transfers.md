# Transfers

## What a transfer is

*Where:* `internal/pairing`, `internal/ledger` · *Updated:* 2026-11-29

A transfer is two stored rows, one leaving a wallet (negative) and one arriving in another (positive), kept as a pair. Both sides stay in the export with the category `Transfer` (`ledger.TransferCategory`), so each Spendee wallet's balance matches its bank. Pairing sets `Transfer` only on a side that is unexported and uncategorized, and never overwrites a category. A pair needs at least one unexported side, and pairing never changes an exported row.

**Why:** dropping one side would break that wallet's balance. One category name is enough to tell Spendee the rows are not spending.

## Id pairs and the bare id

*Where:* `internal/pairing` · *Updated:* 2026-11-29

`Auto` first pairs open rows in different accounts that share a non-empty `ledger.BareSourceID` (the source id without `/in` or `/out`), one negative and one positive, unless that pair was unpaired before. It needs exactly one row on each side for the id, or it skips the id without asking. Category, currency and amount don't matter, so a Wise conversion pairs across currencies. `FEE-BALANCE-4` never meets `BALANCE-4`: the bare id must be equal, not a prefix.

**Why:** Wise prints one id on both sides of a conversion or balance move, which is proof the rows belong together. Anything ambiguous is left to the amount rules.

## Amount candidates and the window

*Where:* `internal/pairing` · *Updated:* 2026-11-29

Two open rows are amount candidates when the out is negative and the in is its exact opposite, they are in different accounts with the same currency, both are uncategorized or `Transfer`, they are within `Window` (5 days, inclusive) and the pair was never unpaired. The window compares every date of one row with every date of the other: `Date` and, when set, `Posted`. Rows are indexed by currency and amount, so a large ledger is never compared all against all. `Auto` pairs an edge (`ByAmount`) only when each end has exactly one candidate.

**Why 5 days:** the spec says about 5 days, and a card payment posts a few days after the chequing debit. Checking both dates catches a card row whose transaction date is late but whose posting date is close.

## Wording never decides a transfer

*Where:* `internal/pairing` · *Updated:* 2026-11-29

Pairing never reads a description to decide whether a row is a transfer. Candidates come from amount, sign, accounts and window alone. Wise's shared id is the one exception, and a pair rule reads the description only to remember which destination the user chose for rows like it. A row saying "TRANSFER" with no counterpart stays an ordinary row.

**Why:** a statement may say only "withdrawal", and each card issuer words a payment its own way ("PAYMENT THANK YOU", "PAYMENT RECEIVED", "Paiement reçu"). Matching words would miss real transfers and catch false ones.

## Only uncategorized or Transfer rows pair by amount

*Where:* `internal/pairing` · *Updated:* 2026-11-29

Amount pairing, auto mirroring and mirror offers only consider rows that are uncategorized or already `Transfer`.

**Why:** a categorized row is the user's call. This also keeps e-wallet top-ups and refunds, which often match another row's amount, from being paired.

## Questions, pair rules and the rule filter

*Where:* `internal/pairing` · *Updated:* 2026-11-29

An ambiguous match becomes a question; pairing never guesses. `Questions` asks about:

- each out row with two or more candidates;
- each in row with two or more candidates, when every one of those candidates has exactly one (so a 2-out/2-in group gives two questions, 1 out/2 in gives one, 2 out/1 in gives one);
- each row with a candidate that was sent to a mirrored wallet;
- each row a rule would send to a mirrored wallet while a tracked candidate exists (`SendTo`).

`Confirm` recomputes the candidates and refuses an edge that is not among them, with "these two rows aren't a transfer candidate any more; reload". It stores the pair `ByUser` and, when asked, a contains pair rule on one side's description naming the other side's account, then runs `Auto`. An identical stored rule is not stored again.

Before counting candidates, pair rules filter the edges, and an edge must survive from both ends:

- A row matching rules on its own account keeps only candidates in those rules' other accounts (the union when several match). Rules naming a mirrored account are left out of this filter.
- A row with exactly one candidate ruled to it (the candidate matches a rule naming this row's account) keeps only that one.

**Why:** the page sends only IDs and a pattern, so Go re-derives the choice and refuses anything stale. The filter makes a remembered choice settle next month's same ambiguity without a question.

## Mirrored wallets and offers

*Where:* `internal/pairing` · *Updated:* 2026-11-29

A mirrored wallet has no statements: its rows are generated from tracked rows. `Offers` lists every open, unexported row of a tracked account that is uncategorized or `Transfer`, is not a question's row, and has a mirrored wallet in its currency it was never unmirrored from. `MirrorTo` accepts only a row offered that wallet now, or a question's row whose `SendTo` is that wallet, and a non-blank pattern ("the pattern to remember is empty"). It sends the row with a contains pair rule naming the wallet, then runs `Auto`. On later runs `Auto` sends each open row whose matching rules name exactly one account, a mirrored one, when the row has no tracked candidate, one `AddMirrorRows` call per wallet.

**Why:** what goes to a GIC or similar wallet is the user's pick, not a heuristic. The rule repeats the pick for rows like it.

## Import order doesn't matter

*Where:* `internal/pairing`, `internal/ledger` · *Updated:* 2026-11-29

`Auto`, `Questions` and `Offers` read every open row in the ledger on each run, never only the last file's. A rule to a mirrored wallet yields to a stored tracked candidate: the row becomes a question with `SendTo` instead of being mirrored. A row sent to a mirrored wallet whose generated row is unexported stays a candidate for a late counterpart, which is always asked about, never auto-paired. Choosing it calls `ledger.ReplaceMirror`, which in one SQL transaction deletes the generated row (with its statement and file once empty), records a mirror refusal and stores the user's pair; it refuses when the generated row is exported or the other side is categorized.

**Why:** the user may import years of one bank before another. A decision made from whatever happened to be stored first would differ by order.

## Unpairing is remembered

*Where:* `internal/pairing`, `internal/ledger` · *Updated:* 2026-11-29

An unpaired pair stays refused and is never made again, by id or by amount, and its rows are not asked about together. An unmirrored row is never sent to that wallet again; it stays offered other mirrored wallets in its currency. `Pending` lists live pairs with an unexported side, newest first, for the Transfers screen.

**Why:** the user's correction must survive the next `Auto` run.

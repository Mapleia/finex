# Transfers

## What a transfer is

*Where:* `internal/pairing`, `internal/ledger` · *Updated:* 2026-12-03

A transfer is two stored rows, one leaving a wallet (negative) and one arriving in another (positive), kept as a pair. Both sides stay in the export with the category `Transfer` (`ledger.TransferCategory`), so each Spendee wallet's balance matches its bank. Pairing sets `Transfer` only on a side that is unexported and uncategorized, `Transfer` or categorized by a rule, and never overwrites a category set by hand. A pair needs at least one unexported side, and pairing never changes an exported row or a held one (in a saved export not yet confirmed; see "Import order and late rows").

**Why:** dropping one side would break that wallet's balance. One category name is enough to tell Spendee the rows are not spending.

## Id pairs and the bare id

*Where:* `internal/pairing`, `internal/statement`, `internal/ledger/pairs.go` · *Updated:* 2026-12-03

Only a format whose parser sets `statement.Parser.SharedIDs` takes part; today that is Wise, whose conversion carries one `TransferWise ID` on both balances' rows. `appcore` passes those parser IDs to `pairing.Auto`. `Auto` first pairs rows of one such format, in different accounts, that share a non-empty `ledger.BareSourceID` (the source id without `/in` or `/out`), one negative and one positive, within `ledger.PairWindow` (5 days, on `Date` or `Posted`), unless that pair was refused before. Ids are compared within one format only (`Txn.Format`, the parser ID of the row's file), so another format's id never meets a Wise one. Like amount pairs, both rows must be uncategorized, `Transfer` or categorized by a rule, and at least one must be unexported. Exactly one row on each side must carry the id; otherwise the id is skipped and not asked about. The amounts may differ, since the two sides of a conversion are in different currencies. `FEE-BALANCE-4` never meets `BALANCE-4`: the bare id must be equal, not a prefix. `ledger.AddPairs` refuses a `ByID` pair across two formats or outside the window.

**Why:** a shared id is proof only where the format says both sides carry it. Other formats' ids (an OFX `FITID`, a card reference) are unique within one account at most, so a coincidental match months apart would otherwise become a pair. The category and export checks are the same as for every automatic pair, so a row the user categorized is never taken.

## Amount candidates and the window

*Where:* `internal/pairing` · *Updated:* 2026-12-03

Two open rows are amount candidates when the out is negative and the in is its exact opposite, they are in different accounts with the same currency, both are uncategorized, `Transfer` or categorized by a rule, they are within `ledger.PairWindow` (5 days, inclusive) and the pair was never unpaired. The window compares every date of one row with every date of the other: `Date` and, when set, `Posted`. Rows are indexed by currency and amount, so a large ledger is never compared all against all. `Auto` pairs an edge (`ByAmount`) only when each end has exactly one candidate.

**Why 5 days:** the spec says about 5 days, and a card payment posts a few days after the chequing debit. Checking both dates catches a card row whose transaction date is late but whose posting date is close.

## Wording never decides a transfer

*Where:* `internal/pairing` · *Updated:* 2026-11-29

Pairing never reads a description to decide whether a row is a transfer. Candidates come from amount, sign, accounts and window alone. A source id shared by both sides, in a format that declares shared ids (Wise), is the one exception, and a pair rule reads the description only to remember which destination the user chose for rows like it. A row saying "TRANSFER" with no counterpart stays an ordinary row.

**Why:** a statement may say only "withdrawal", and each card issuer words a payment its own way ("PAYMENT THANK YOU", "PAYMENT RECEIVED", "Paiement reçu"). Matching words would miss real transfers and catch false ones.

## Only uncategorized, Transfer or rule-categorized rows pair

*Where:* `internal/pairing`, `internal/ledger/pairs.go`, `mirror.go` · *Updated:* 2026-12-03

Id pairing, amount pairing, auto mirroring and mirror offers only consider rows that are uncategorized, already `Transfer`, or categorized by a rule (`Txn.RuleID` set). `ledger.Txn.Movable` is the check, used by pairing and `export.MaybeTransfers`; pairing and `categorize.ApplyRules` also skip `ledger.Txn.Exported` rows (in a batch or held). The ledger repeats it in `setTransfer`'s SQL and `pairRow.movable` for mirrors, which work on other shapes. A row pairing takes becomes `Transfer` with no rule id, since pairing is now its category's source.

**Why:** a category set by hand is the user's call, and this keeps e-wallet top-ups and refunds, which often match another row's amount, from being paired. A rule's category is not: rules run before pairing at each commit, so a broad rule such as `contains PAYMENT` would otherwise categorize a card payment and hide it from pairing, at that commit and when its other side arrives later.

## Questions, pair rules and the rule filter

*Where:* `internal/pairing` · *Updated:* 2026-12-02

An ambiguous match becomes a question; pairing never guesses. `Questions` asks about:

- each out row with two or more candidates;
- each in row with two or more candidates, when every one of those candidates has exactly one (so a 2-out/2-in group gives two questions, 1 out/2 in gives one, 2 out/1 in gives one);
- each row with a candidate that was sent to a mirrored wallet;
- each row a rule would send to a mirrored wallet while a tracked candidate exists (`SendTo`).

`Confirm` recomputes the candidates and refuses an edge that is not among them, with "these two rows aren't a transfer candidate any more; reload". It stores the pair `ByUser` and, when asked, a contains pair rule on one side's description naming the other side's account. An identical stored rule is not stored again. `Reject` answers a question with "none of these": it refuses each current candidate pair of the row, and its `SendTo` mirror, so the question doesn't come back, and the row stays unpaired.

`Confirm`, `MirrorTo` and `Reject` return only the error of the user's write. `appcore` runs `Auto` after each of them and after every other write that can change a candidate (see "Transfers API" in `app.md` for the list), in the same transaction: if `Auto` fails, the user's choice is rolled back too and the error says it wasn't saved.

Before counting candidates, pair rules filter the edges, and an edge must survive from both ends:

- A row matching rules on its own account keeps only candidates in those rules' other accounts (the union when several match). Rules naming a mirrored account are left out of this filter.
- A row with exactly one candidate ruled to it (the candidate matches a rule naming this row's account) keeps only that one.

**Why:** the page sends only IDs and a pattern, so Go re-derives the choice and refuses anything stale. The filter makes a remembered choice settle next month's same ambiguity without a question. Without "none of these", the only way out of a wrong question would be to categorize the row.

## Mirrored wallets and offers

*Where:* `internal/pairing` · *Updated:* 2026-12-03

A mirrored wallet has no statements: its rows are generated from tracked rows. `Offers` lists every open, unexported row of a tracked account that is uncategorized, `Transfer` or categorized by a rule, is not a question's row, and has a mirrored wallet in its currency it was never unmirrored from. `MirrorTo` accepts only a row offered that wallet now, or a question's row whose `SendTo` is that wallet. Its `remember` argument says whether to save a rule: when true it needs a non-blank pattern ("the pattern to remember is empty") and sends the row with a contains pair rule naming the wallet; when false it sends the row alone and ignores the pattern, so a row with a blank description can still be sent. On later runs `Auto` sends each open row whose matching rules name exactly one account, a mirrored one, when the row has no tracked candidate, one `AddMirrorRows` call per wallet.

**Why:** what goes to a GIC or similar wallet is the user's pick, not a heuristic. The rule, when the user asks for it, repeats the pick for rows like it.

## Import order and late rows

*Where:* `internal/pairing`, `internal/ledger`, `internal/appcore/wallets.go` · *Updated:* 2026-11-30

`Auto`, `Questions` and `Offers` read every open row in the ledger on each run, never only the last file's. The guarantee: a decision stays open, and is asked about again when a new row contradicts it, until one of its sides is exported or held. An exported or held row is never changed.

- An automatic amount pair whose sides are both unexported takes part in every run. When a rival row gives either side another candidate, `Auto` deletes the pair without refusing it (`ledger.DropAutoPairs`), and the rows become a question. `ByUser`, `ByID` and `ByMirror` pairs stay.
- An id pair takes precedence over an automatic amount pair. When a row in such a pair (both sides unexported) completes an id pair, `Auto` drops the amount pair first; its partner is open again, uncategorized, and may pair by amount or be asked about. An amount pair with an exported side stays, and the id pair is not made. The two Wise sides and an unrelated row give the same pairs in every import order (`TestIDPairBeatsAmountPairInAnyOrder`).
- Pairing owns only uncategorized and `Transfer` rows. When the user gives one side of an automatic amount pair another category, the next run drops the pair and the other side goes back to uncategorized. `ByID`, `ByUser` and `ByMirror` pairs stay paired when a side is recategorized (`TestRecategorizedSideUndoesAutoPair`).
- A row of a saved export the user hasn't confirmed yet is held (`ledger.Hold`): pairing treats it as exported, so the ledger still matches the file being imported into Spendee. `appcore` holds the rows when the export is saved and releases them when it is confirmed, rebuilt, its account is removed, one of its rows is gone, or the app restarts. A pair with a held side is still listed by `Pending`, and the Transfers screen tags that side "Saved export".
- A rule to a mirrored wallet yields to a stored tracked candidate: the row becomes a question with `SendTo` instead of being mirrored.
- A row sent to a mirrored wallet whose generated row is unexported stays a candidate for a late counterpart, which is always asked about, never auto-paired. Choosing it calls `ledger.ReplaceMirror`, which in one SQL transaction deletes the generated row (with its statement and file once empty), records a mirror refusal and stores the user's pair. It refuses when the generated row is exported or the other side is categorized.

With a mirror rule, which row is asked depends on order (the deposit against the mirrored row, or the purchase with `SendTo`), but both orders ask, and confirming gives the same pair. Once the generated row is exported, a late counterpart is no longer asked about.

**Why:** the user may import years of one bank before another. Automatic decisions made from whatever happened to be stored first must not stick when a later file contradicts them.

## Unpairing and refusals are remembered

*Where:* `internal/pairing`, `internal/ledger`, `internal/appcore/transfers.go` · *Updated:* 2026-12-03

An unpaired pair, and a candidate pair the user answered "none of these" to, stays refused and is never made again, by id or by amount, and its rows are not asked about together. An unmirrored or declined row is never sent to that wallet again; it stays offered other mirrored wallets in its currency. `Pending` lists live pairs with a side not in Spendee (a held side counts as not in Spendee), newest first, for the Transfers screen.

Every Transfers write ends with `Core.pairAll`, which re-checks the rules before and after pairing, in one transaction (see "The rules are re-checked after every change" in `categorization.md`). So when Unpair, a pair dropped for a rival row (`DropAutoPairs`) or an account removal blanks `Transfer`, a side the rules match gets its rule's category and id back at once; a side no rule matches stays uncategorized. A pair doesn't record a side's earlier category, so this holds for both sides.

`Auto` writes each stage in one call. When the ledger refuses it, `Auto` writes the items one at a time, skips each one refused and reports them in its error, so one bad pair can't block the rest.

**Why:** the user's correction must survive the next `Auto` run, and a single bad write must not stop pairing for good.

## Unpaired transfers are listed with their candidates

*Where:* `internal/pairing` (`UnpairedTransfers`), `internal/appcore/transfers.go`, `cmd/finex/frontend/src/transfers.ts` · *Updated:* 2026-12-12

A row the user categorized `Transfer` by hand, with no other side yet, used to show on the Transfers screen only when pairing happened to ask about it. `pairing.UnpairedTransfers` now lists every unexported, unheld row categorized `Transfer` that is in no live pair and that no question or offer lists, newest first. A pair the user refused leaves its rows listed, now with no candidate. Each row carries its candidates, taken from the same candidate graph as `Questions`, so the match rules (amount, sign, other account, window, unpaired, movable) exist once.

The page shows the rows in an "Unpaired transfers (N)" section after the questions and offers and before Paired; with none, the section is absent. "Not a transfer" calls `EditRow` with category "" and the row's own labels (`UnpairedTransfer.Labels`), so Go's refusals apply: a rule or a pairing that sets the category again rolls the edit back, and Go's sentence is shown. "Pair with…" appears only when the row has candidates and confirms through `ConfirmPair`, which re-checks the pair in Go; it never saves a pair rule. With no candidates the row says "No matching row in another wallet. Import the other side, or mark it not a transfer."

**Why:** a row marked as a transfer by hand is otherwise invisible until its other side is imported and happens to be ambiguous; listing it lets the user pair it or take the mark back.

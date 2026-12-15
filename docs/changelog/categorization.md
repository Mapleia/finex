# Categorization

## Match modes

*Where:* `internal/categorize/categorize.go`, `internal/ledger/rules.go` · *Updated:* 2026-11-29

A search or rule compares its text with a transaction's description, ignoring case and surrounding spaces. `contains` matches when the text is a substring of the description. `exact` matches when the text is the whole description. One function, `ledger.MatchMode.Matches`, serves the search, the saved rules and the pair rules. Blank text and an unknown mode are errors: `Search` and `Apply` refuse them, and `Matches` itself returns false, so an empty pattern never selects every row. An `exact` search that finds nothing returns an empty list, not an error.

**Why:** a blank pattern as "match everything" would let one stray click recategorize the whole ledger. Regular expressions are left out of v1; two modes cover the panel.

## Every row is listed, whatever its date

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-11-27

`Search` and `Queue` read every account's rows, newest first, including rows dated before the account's `Start`. `Search` lists categorized and exported rows too. `Queue` lists only rows with no category and no export batch.

**Why:** `Start` is only a backfill hint. Hiding rows dated before it would leave rows that are exported but never offered for categorizing.

## Labels ignore case, and Apply only adds them

*Where:* `internal/categorize/categorize.go`, `internal/categorize/labels.go` · *Updated:* 2026-12-03

Two labels that differ only in case are one label. A label's canonical spelling is the one used most on rows and rules, and on a tie the one that sorts first; `LabelUsage` lists that spelling. `Apply` and the rules add labels to a row's existing labels, keeping the existing ones and their order. Added labels are trimmed, blanks are dropped, each appears once ignoring case, and a label containing `,` is refused (the same rule as `ledger.AddRule`). A label already in use under another spelling is stored, on the row and on a remembered rule, in its canonical spelling, and a row that already holds any spelling of it gets no second copy. Go decides the spelling; the page's spelling is not trusted. Rows that already hold case-duplicates keep them until a removal touches them.

`ledger.SetCategoryEach` writes category and labels exactly as given. `Apply` therefore passes each row's current category when the change sets none, so a labels-only change never blanks a category. `ApplyRules` sets the category only from a rule that has one, so a labels-only rule never blanks one either.

**Why:** "home" and "Home" are one label to the user, and Spendee would show both. Choosing the most used spelling keeps the one the user has typed most.

## Removing a label

*Where:* `internal/categorize/labels.go`, `internal/appcore/categorize.go` · *Updated:* 2026-11-27

`RemoveLabel(name)` takes every spelling of the label off every row, exported or not, and every rule, in one `ledger.SetLabelsEach` call, so a failure changes nothing. A rule left with no category and no labels is deleted in the same transaction. The result counts the rows changed, those of them already exported (`InSpendee`), the rules edited and the rules deleted (`RulesDeleted`). A blank name, one containing `,`, and one nothing holds are errors. Suggestions come from live rows and rules, so a removed label is never suggested again.

`Usage` (`Core.LabelUsage`) lists each label in its canonical spelling with the rows that hold it in any case, the rules that hold it, and how many of those rows are exported, sorted ignoring case. A row's case-duplicates count once.

**Why:** a mistyped label must be removable and must stop being suggested, so it goes from every row. Labels on an exported row are finex's own record and play no part in batching, so the row keeps its batch; finex can't change Spendee, so `InSpendee` tells the user how many rows to fix there. A rule with nothing left to set would match rows and do nothing.

## Usage of a category, and the rows behind a category or label

*Where:* `internal/categorize/usage.go`, `labels.go`, `internal/appcore/categorize.go` · *Updated:* 2026-12-15

`CategoryUsage` (`Core.CategoryUsage`) lists every category in the stored list order with the rows and rules that name it, using the same `Use` (`UsageView`) as labels. A category with no rows is listed; a category that rows hold but the list lacks is not. `Exported` counts rows in an export batch and held rows, the rows `EditCategories` leaves alone, so "Rows - Exported" is how many a delete uncategorizes. `RowsWith(kind, name)` (`Core.RowsWith`) returns the rows of a category (exact name) or label (any case, like `Usage`), newest first, never nil. It trims the name and refuses a blank one and any kind but "category" or "label". `UsageRow` is the page's row: it carries the wallet and the export batch's date (`BatchDates`, as the wallet view does) that `MatchView` lacks.

**Why:** the page is untrusted, so Go owns the kind and name checks. The Categories tab needs counts from Go to tell the user what a delete will do.

## Apply refuses stale or empty requests

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-12-03

`Apply` takes the row ids the page selected and the query that produced them. It re-runs the search and refuses the whole call, writing nothing, if any id is not in the results now, an id is repeated, no ids are given, the change sets no category and no label after cleaning, or the category is not in the category list. It validates the query, and so the rule it would save, before it writes any row. It writes all rows in one `SetCategoryEach` call, then saves the rule when asked to remember. Every row it writes, for a category or only labels, becomes manual (`RuleID` 0), and with remember too: the user picked each one. Rows the new rule categorizes on later imports get its id.

`Result.Changed` counts rows whose category or labels differ after the call. `Result.Exported` counts those that were already exported, so the page can tell the user to make the same edit in Spendee. The ledger is changed either way.

**Why:** a manual row is never taken by pairing, and the user's pick is a manual choice. The page's ids can be old: rows may have been recategorized, or the search text changed, since the list was drawn. Go re-checks and the page is not trusted.

## Rules: the most specific category, every label

*Where:* `internal/categorize/categorize.go`, `internal/ledger/rules.go` · *Updated:* 2026-12-03

When several rules match a row, the category comes from the most specific one: `exact` before `contains`, then the longer pattern, then a rule with an amount bound before one without, then the older rule (lower id). `ledger.Rules()` returns the rules in that order, and it is the only place the order is written: `ApplyRules` takes the first matching rule that has a category, and the Categorize page lists the rules as Go returns them, so the list shows what applies. The row records the winning rule's id (`RuleID`). The labels are the union of every matching rule's labels. A rule whose category has left the category list adds its labels only.

**Why:** with `UBER` and `UBER EATS` both saved, the food delivery should be Food whichever rule came first. Specificity gives that without the user ordering rules by hand, which the user chose not to have. A labels-only rule (say, label `Acme`) never hides a category rule, or a payroll row would get the label and stay uncategorized. A category removed from the list can't be exported as a known category, so its rule contributes only labels.

## The rules are re-checked after every change

*Where:* `internal/categorize/categorize.go`, `internal/appcore/transfers.go` · *Updated:* 2026-12-03

`ApplyRules` re-checks every row the rules may set: unexported, not held, and either uncategorized or categorized by a rule (`RuleID` set). Each such row gets the current winner's category and id; a rule-set row that no rule matches any more becomes uncategorized and returns to the queue. Rows set by hand, pairing's `Transfer` rows (no rule id), and exported or held rows are never touched. A held row is in a saved export, so it must keep matching that file until the export is confirmed or rebuilt. A row is written when its category, rule or labels changed, so a second run changes nothing; `ApplyRules` returns the ids of the rows whose category or labels changed.

`Core.pairAll` runs `ApplyRules`, then pairing, then `ApplyRules` again, inside the caller's transaction. Every write that can change a rule or a row's category ends with it: a commit, Apply (with or without Remember), `RemoveRule`, `AddCategory` (a rule naming a category not in the list applies once it is back), Unpair, the other Transfers answers, account edits and removal, category edits, and saving or confirming an export. So a new rule categorizes open rows at once, a more specific rule takes over rows an older one set, and a deleted rule's rows fall to the next matching rule or back to the queue. `pairAll` reports the distinct rows the two passes changed; a commit shows that as Categorized. If pairing or the rules fail, the rule write and the re-check roll back together, and the error starts with "Not saved:".

Labels only add. They aren't tracked per rule, so a re-check can't remove a label an old or deleted rule gave a row.

**Why:** what the rules list shows should be what the rows have, without waiting for the next commit. The second pass covers rows pairing lets go inside the same run (an automatic pair dropped for a rival row). Pairing treats uncategorized and rule-set rows alike, so running the rules on both sides of it changes no pairing result. Rows × rules substring checks on every write are cheap at personal-ledger scale.

## Transfer belongs to pairing

*Where:* `internal/ledger/rules.go`, `internal/ledger/ledger.go` · *Updated:* 2026-12-03

`AddRule` refuses a rule whose category is `Transfer`: "Transfer is set by pairing, not by rules." Apply with Remember and category `Transfer` therefore saves nothing; Apply without Remember still sets it by hand. Migration 9 clears the ledgers that already hold such a rule: a `Transfer` rule with labels keeps only its labels, one without is deleted, and each unexported, unheld row such a rule set goes back to uncategorized with no rule id, for the rules and pairing to decide at the next write. A side of a live pair keeps its `Transfer`: migration 8's backfill never gives such a row a rule id, and migration 9 skips it too.

**Why:** a `Transfer` row with a rule id would sit outside both the re-check and pairing's own logic, so a deleted or narrowed rule could never release it. Pairing decides what is a transfer; a rule that says so would also skip the candidate check that keeps top-ups and refunds from being paired.

## Paired rows can't be ticked

*Where:* `internal/categorize/categorize.go` (`Match.Paired`, `Apply`), `internal/appcore/categorize.go` (`MatchView.Paired`), `cmd/finex/frontend/src/categorize.ts`, `categorize-state.ts` (`tickable`) · *Updated:* 2026-12-12

Search and the queue mark each row that is a side of a live pair (a refused pair doesn't count). The page shows those rows, tagged `Paired`, with a disabled tick box. They never start ticked, Select all skips them, and they never count as selected. Apply refuses a paired ID before writing anything: `row N is paired as a transfer; unpair it on the Transfers screen to change it`. To change one, unpair it first.

**Why:** a paired row's category is its pair's. Apply used to let a paired row be recategorized, which left a pair whose rows weren't `Transfer`. The user wants paired rows kept out of review.

## The side panel sends a query, IDs and a change

*Where:* `internal/appcore/categorize.go`, `cmd/finex/frontend/src/categorize.ts` · *Updated:* 2026-11-27

The categorize screen has a review queue on the left and, on the right, a Category field, a Labels field, a Similar search (contains or exact, about 200 ms after typing stops) and an "only uncategorized" box. Every match is listed. Categorized rows are dimmed and start unticked. Rows already exported carry an "in Spendee" mark.

Apply sends the search text and mode, the IDs of the ticked rows that are visible, the category, the labels and the remember flag. It sends no row data. Go re-runs the search, re-checks every ID and writes (see "Apply refuses stale or empty requests"). Afterwards the page re-reads the queue, the rules and the search from Go, so the table reflects what is stored. Blank Similar text never reaches Go: the page shows no matches.

**Why:** the page's lists can be old. Passing only IDs and the query keeps the ledger the one authority on what a row is.

## Exported rows: the change is made, and the message says so

*Where:* `internal/appcore/categorize.go` · *Updated:* 2026-11-27

`Apply` returns `Rows changed: N.` and, when some changed rows were already exported, adds ` M of them are already exported; change them in your budgeting app too.` The ledger changes either way. The wording avoids plurals ("1 rows").

**Why:** Spendee has no import update, so an exported row's new category has to be edited there by hand.

## A new category enters the list only through "Add to list"

*Where:* `internal/appcore/categorize.go`, `cmd/finex/frontend/src/categorize.ts` · *Updated:* 2026-12-03

The Category field suggests the user's own list. A name that is not in the list disables Apply and shows an "Add to list" button. That button is the only way a new name gets in from this screen; `AddCategory` trims the name, refuses a blank or repeated one, and runs the rules and pairing in the same transaction. Go refuses a category outside the list in `Apply` too.

**Why:** free typing on each apply would fill the list with typos ("Grocries"), and each one becomes a new category in Spendee.

## Editing one row from the wallet screen

*Where:* `internal/categorize/categorize.go` (`Edit`), `internal/appcore/categorize.go` (`EditRow`), `cmd/finex/frontend/src/wallets.ts`, `wallets-state.ts` (`editCategory`) · *Updated:* 2026-12-12

On the wallet screen, an unexported row's category and labels can be edited. The form sets the row's exact state: a blank category leaves the row uncategorized, and a label left out is removed. That is unlike Apply, which only adds labels. The row becomes manual (no rule_id), and pairing runs in the same transaction. A blank category that a rule or pairing sets again in that transaction is refused and nothing is saved: the rules re-check every uncategorized row, and pairing takes a now-movable row that has a unique counterpart. The error names the rule's pattern, or says a transfer pairing sets it. Amount, date and description can't be edited, because they prove the statement balances and dedupe reads them. Go refuses a row that is exported or held in a saved export, and the page shows "In Spendee" or "In a saved export" in place of the Edit button. The Category field is the same suggestion field as on Categorize (`pickField`), with "Uncategorized" as its placeholder when blank. The category must be in the list, except the row's own kept unchanged: the form adds it to the suggestions when the list no longer has it, so editing only the labels keeps it. A typed name that isn't listed is refused on the page before saving (`editCategory`), and again by Go.

**Why:** Apply works from a search, which is slow for fixing one row while reading a statement. Removing a label here is safe because it is an explicit edit of one row. Exported rows are locked because Spendee can't update an imported row.

## Amount bounds on a search and its rule

*Where:* `internal/ledger/rules.go` (`AmountIn`, `CheckRange`, migration 10), `internal/categorize/categorize.go`, `internal/appcore/categorize.go`, `cmd/finex/frontend/src/categorize-state.ts` (`typingOp`) · *Updated:* 2026-12-05

A search can have an amount condition, picked from a dropdown: any amount, =, <, ≤, >, ≥ or between. Go turns it into inclusive bounds, a smallest amount, a largest or both, and a rule saved from that search keeps them. Every supported currency has 0 or 2 decimals, so "< 50" is stored exactly as "≤ 49.99", and the rules list shows it that way. The amount boxes are number inputs, so only numbers can be typed; Go still parses and checks what arrives. Bounds are inclusive and compare the amount's size, ignoring its sign, so "up to 50" fits a $40 debit and a $40 refund alike. They are stored as hundredths of the currency unit (50.00 is 5000; for yen, 5000 is 50 yen), so one rule works in every wallet's currency and the comparison is exact, with no rounding. A negative bound, a bound above 10 trillion units (which would overflow the comparison), or a smallest above the largest, is refused. A blank bound means no limit. While the amounts are being typed, the search uses no condition until there is an amount (or, for "<", one above 0), and "between" searches as "≥" until the second amount is typed and not below the first, so half-typed input doesn't raise errors.

**Why:** one payee can mean two categories by amount. For example, one rental company's debits are rent when over $1000 and utilities when under $50. The description alone can't tell them apart. Amounts are compared without their sign so that a bound means "how big", the way people say it.

## Rule suggestions

*Where:* `internal/categorize/suggest.go` · *Updated:* 2026-12-14

`Suggest` offers `contains` rules from the user's own categorizing, per the rule-suggestions spec. Candidates are runs of 1–3 words (a word with no letter is dropped and breaks a run) from categorized, non-Transfer rows; each is counted with `ledger.Contains`, so it counts exactly the rows the saved rule would match. A candidate needs `MinRows` (3) rows in one category. A row in another category is a kept exception only when the rule the rules give it (by `matching` and `pick`, as `ApplyRules` picks it) outranks the candidate in `ledger.Rules()` order and gives the row its current category. This holds for rows the rule set and for rows Apply with "Remember as rule" left manual. A row with no such rule, or whose rule the candidate would outrank, blocks the candidate. When no row is free of an outranking rule, the category is the one with the most rows. A candidate is dropped when its category is not in the category list (a removed or renamed one), when dismissed, when a shorter kept candidate with the same category matches all its rows and more, when a longer one matches exactly the same rows (of TIM, HORTONS and TIM HORTONS over the same rows, only TIM HORTONS shows; equal-length twins both show), or when the existing rules (by `matching`, as `ApplyRules` applies them) already give its category to every row it matches. The list is ordered by rows caught, then agreeing rows, then pattern, and capped at `MaxSuggestions` (20).

**Why:** "kept" and "already covered" ask the rules, not each row's `RuleID`: Apply with "Remember as rule" leaves the picked rows manual, so a just-saved suggestion would otherwise stay listed and its exceptions would block it. A rule in a category no longer in the list can't be saved, so neither is its suggestion. Each pattern is judged only against the rows that contain its first word, found through an index of the distinct whitespace-separated tokens (a word has no space, so a match lies inside one token); this gives the same result as checking every row. A benchmark on 5,000 categorized and 500 queued rows with unique reference words took about 2.6 s before and 0.16 s with the index.

## Redundant older rules

*Where:* `internal/categorize/suggest.go` · *Updated:* 2026-12-14

`Redundant` lists the rules older than a `contains` rule that it makes redundant: the same category, labels it has (ignoring case), no amount bound, and a pattern containing its pattern. The list is judged as a set: in priority order, a rule joins it only if removing it together with those already listed changes no stored row's category, that is, for every row a listed rule matches, the rule that wins the row (`winner`, as `ApplyRules` picks it) gives the same category as now. An exact or bounded new rule makes none redundant, since it doesn't match every row the older one does. `RemoveRedundant` checks each id against those conditions, then checks the exact id set jointly, and removes the rules only if all pass; the caller runs it in `appcore`'s transaction, which re-runs the rules.

**Why:** removing a redundant rule must change nothing. The four pattern conditions alone miss a rule ranked between the two: with an older SAMPLE COFFEE → Food, COFFEE BAR → Groceries and a new COFFEE → Food, removing SAMPLE COFFEE would move a SAMPLE COFFEE BAR row to Groceries. Checking each rule alone is not enough either: with SAMPLE COFFEE BAR and SAMPLE COFFEE → Food, E COFFEE → Groceries and a new COFFEE → Food, either Food rule alone can go, since the other still wins the row, but removing both lets E COFFEE win. The check covers stored rows only. A stale page must not delete a rule that still decides a row. Exported and held rows count too, though `ApplyRules` never changes them: the check errs on the safe side.

## Suggestions on the Categorize page

*Where:* `internal/appcore/categorize.go`, `cmd/finex/frontend/src/categorize.ts`, `categorize-state.ts` · *Updated:* 2026-12-14

A "Suggested rules · N" section sits beside "Rules · N"; N counts the suggestions that would catch an uncategorized row, and only those show at first. The rest wait behind "Show N more" (and "Show fewer"); with none catching, the list says "None would catch an uncategorized row right now." The choice lasts until the app closes. Each line reads `"COFFEE" → Food & Drinks · 3 rows agree · would also catch 1 uncategorized`; the catch is left out when it is 0, and ` · 1 exception kept by rule "…"` is added when rules keep exceptions. Clicking a line fills the form as a contains search for the pattern with the category, clears labels and the amount condition, and runs the search; the user saves it with Apply and Remember as rule. A × dismisses a pair at once and focus moves to the next line's ×, or to the section's summary when none is left; a nested "Dismissed · N" list restores it, each Restore button labelled with its pattern. Dismiss, Restore and Remove them show a failure as a toast with Go's text. The lists reload after every Apply, dismiss and restore, so Go stays the one source of the list. Dismiss and restore are each one SQL statement, so they need no `c.atomic`.

**Why:** filling the existing form reuses the live match list and Apply, so a suggestion needs no rule editor of its own.

## Removing covered rules after Apply

*Where:* `internal/appcore/categorize.go` (`ApplyView.RuleID`, `Redundant`; `RemoveRedundant`), `categorize.ts` · *Updated:* 2026-12-14

When Apply saves a rule, `ApplyView` carries its ID and `categorize.Redundant`'s older rules (never nil), listed inside Apply's transaction, so an error from Apply always means nothing was saved. The page shows them in the shared confirm box with **Remove them** and **Keep**; its opener is "Remember as rule", which stays focusable when Apply is disabled. `RemoveRedundant` runs in `pairedWrite`, so the rules re-run in the same transaction: no row changes category, and the rows an older rule decided are credited to the new rule. Go re-checks every ID, so a stale offer removes nothing.

**Why:** the page is untrusted and the rules may have changed since the offer; `categorize.RemoveRedundant` refuses any rule that is no longer covered.

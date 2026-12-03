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

*Where:* `internal/categorize/categorize.go`, `internal/categorize/labels.go` · *Updated:* 2026-11-27

Two labels that differ only in case are one label. A label's canonical spelling is the one used most on rows and rules, and on a tie the one that sorts first (`Spellings`); `Core.Labels()` suggests that spelling. `Apply` and the rules add labels to a row's existing labels, keeping the existing ones and their order. Added labels are trimmed, blanks are dropped, each appears once ignoring case, and a label containing `,` is refused (the same rule as `ledger.AddRule`). A label already in use under another spelling is stored, on the row and on a remembered rule, in its canonical spelling, and a row that already holds any spelling of it gets no second copy. Go decides the spelling; the page's spelling is not trusted. Rows that already hold case-duplicates keep them until a removal touches them.

`ledger.SetCategoryEach` writes category and labels exactly as given. `Apply` and `ApplyRules` therefore pass each row's current category when the change or rule sets none, so a labels-only change never blanks a category.

**Why:** "home" and "Home" are one label to the user, and Spendee would show both. Choosing the most used spelling keeps the one the user has typed most.

## Removing a label

*Where:* `internal/categorize/labels.go`, `internal/appcore/categorize.go` · *Updated:* 2026-11-27

`RemoveLabel(name)` takes every spelling of the label off every row, exported or not, and every rule, in one `ledger.SetLabelsEach` call, so a failure changes nothing. A rule left with no category and no labels is deleted in the same transaction. The result counts the rows changed, those of them already exported (`InSpendee`), the rules edited and the rules deleted (`RulesDeleted`). A blank name, one containing `,`, and one nothing holds are errors. Suggestions come from live rows and rules, so a removed label is never suggested again.

`Usage` (`Core.LabelUsage`) lists each label in its canonical spelling with the rows that hold it in any case, the rules that hold it, and how many of those rows are exported, sorted ignoring case. A row's case-duplicates count once.

**Why:** a mistyped label must be removable and must stop being suggested, so it goes from every row. Labels on an exported row are finex's own record and play no part in batching, so the row keeps its batch; finex can't change Spendee, so `InSpendee` tells the user how many rows to fix there. A rule with nothing left to set would match rows and do nothing.

## Apply refuses stale or empty requests

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-12-03

`Apply` takes the row ids the page selected and the query that produced them. It re-runs the search and refuses the whole call, writing nothing, if any id is not in the results now, an id is repeated, no ids are given, the change sets no category and no label after cleaning, or the category is not in the category list. It validates the query, and so the rule it would save, before it writes any row. It writes all rows in one `SetCategoryEach` call, then saves the rule when asked to remember. Every row it writes, for a category or only labels, becomes manual (`RuleID` 0), and with remember too: the user picked each one. Rows the new rule categorizes on later imports get its id.

`Result.Changed` counts rows whose category or labels differ after the call. `Result.Exported` counts those that were already exported, so the page can tell the user to make the same edit in Spendee. The ledger is changed either way.

**Why:** a manual row is never taken by pairing, and the user's pick is a manual choice. The page's ids can be old: rows may have been recategorized, or the search text changed, since the list was drawn. Go re-checks and the page is not trusted.

## Rules: first category, every label

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-12-03

`ApplyRules` looks at rows with no category and no export batch. For each row, the category comes from the first matching rule (lowest ID) that has one, and the row records that rule's id (`RuleID`). `ApplyRulesTo` does the same for listed rows only; no rows changes nothing. The labels are the union of every matching rule's labels. A rule whose category has left the category list adds its labels only. A row counts as changed only if its category or labels changed, so a second run changes nothing.

**Why:** a labels-only rule (say, label `Acme`) saved before a category rule (`Salary`) must not hide it, or a payroll row would get the label and stay uncategorized. A category that was removed from the list cannot be exported as a known category, so the rule contributes only its labels.

## The side panel sends a query, IDs and a change

*Where:* `internal/appcore/categorize.go`, `cmd/finex/frontend/src/categorize.ts` · *Updated:* 2026-11-27

The categorize screen has a review queue on the left and, on the right, a Category field, a Labels field, a Similar search (contains or exact, about 200 ms after typing stops) and an "only uncategorized" box. Every match is listed. Categorized rows are dimmed and start unticked. Rows already exported carry an "in Spendee" mark.

Apply sends the search text and mode, the IDs of the ticked rows that are visible, the category, the labels and the remember flag. It sends no row data. Go re-runs the search, re-checks every ID and writes (see "Apply refuses stale or empty requests"). Afterwards the page re-reads the queue, the rules and the search from Go, so the table reflects what is stored. Blank Similar text never reaches Go: the page shows no matches.

**Why:** the page's lists can be old. Passing only IDs and the query keeps the ledger the one authority on what a row is.

## Exported rows: the change is made, and the message says so

*Where:* `internal/appcore/categorize.go` · *Updated:* 2026-11-27

`Apply` returns `Rows changed: N.` and, when some changed rows were already exported, adds ` M of them are already in Spendee; change them there too.` The ledger changes either way. The wording avoids plurals ("1 rows").

**Why:** Spendee has no import update, so an exported row's new category has to be edited there by hand.

## A new category enters the list only through "Add to list"

*Where:* `internal/appcore/categorize.go`, `cmd/finex/frontend/src/categorize.ts` · *Updated:* 2026-11-27

The Category field suggests the user's own list. A name that is not in the list disables Apply and shows an "Add to list" button. That button is the only way a new name gets in from this screen; `AddCategory` trims the name and refuses a blank or repeated one. Go refuses a category outside the list in `Apply` too.

**Why:** free typing on each apply would fill the list with typos ("Grocries"), and each one becomes a new category in Spendee.

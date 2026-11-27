# Categorization

## Match modes

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-11-27

A search or rule compares its text with a transaction's description, ignoring case and surrounding spaces. `contains` matches when the text is a substring of the description. `exact` matches when the text is the whole description. One function, `matches`, serves both the search and the saved rules. Blank text and an unknown mode are errors: `Search` and `Apply` refuse them, and `matches` itself returns false, so an empty pattern never selects every row. An `exact` search that finds nothing returns an empty list, not an error.

**Why:** a blank pattern as "match everything" would let one stray click recategorize the whole ledger. Regular expressions are left out of v1; two modes cover the panel.

## Every row is listed, whatever its date

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-11-27

`Search` and `Queue` read every account's rows, newest first, including rows dated before the account's `Start`. `Search` lists categorized and exported rows too. `Queue` lists only rows with no category and no export batch.

**Why:** `Start` is only a backfill hint. Hiding rows dated before it would leave rows that are exported but never offered for categorizing.

## Labels are only added

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-11-27

`Apply` and the rules add labels to a row's existing labels, keeping the existing ones and their order. Added labels are trimmed, blanks are dropped, each appears once, and a label containing `,` is refused (the ledger stores labels as a list and Spendee's CSV separates them with commas). Nothing replaces or removes a label, and v1 has no way to.

`ledger.SetCategoryEach` writes category and labels exactly as given. `Apply` and `ApplyRules` therefore pass each row's current category when the change or rule sets none, so a labels-only change never blanks a category.

**Why:** a label may have been typed by hand. Replacing or removing labels risks losing that, and the user can edit a label in Spendee.

## Apply refuses stale or empty requests

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-11-27

`Apply` takes the row ids the page selected and the query that produced them. It re-runs the search and refuses the whole call, writing nothing, if any id is not in the results now, an id is repeated, no ids are given, the change sets no category and no label after cleaning, or the category is not in the category list. It validates the query, and so the rule it would save, before it writes any row. It writes all rows in one `SetCategoryEach` call, then saves the rule when asked to remember.

`Result.Changed` counts rows whose category or labels differ after the call. `Result.Exported` counts those that were already exported, so the page can tell the user to make the same edit in Spendee. The ledger is changed either way.

**Why:** the page's ids can be old: rows may have been recategorized, or the search text changed, since the list was drawn. Go re-checks and the page is not trusted.

## Rules: first category, every label

*Where:* `internal/categorize/categorize.go` · *Updated:* 2026-11-27

`ApplyRules` looks at rows with no category and no export batch. For each row, the category comes from the first matching rule (lowest ID) that has one. The labels are the union of every matching rule's labels. A rule whose category has left the category list adds its labels only. A row counts as changed only if its category or labels changed, so a second run changes nothing.

**Why:** a labels-only rule (say, label `Acme`) saved before a category rule (`Salary`) must not hide it, or a payroll row would get the label and stay uncategorized. A category that was removed from the list cannot be exported as a known category, so the rule contributes only its labels.

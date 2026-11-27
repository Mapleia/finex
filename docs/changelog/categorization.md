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

`Apply` and the rules add labels to a row's existing labels, keeping the existing ones and their order. Added labels are trimmed, blanks are dropped, each appears once, and a label containing `,` is refused (the same rule as `ledger.AddRule`). Nothing replaces or removes a label, and v1 has no way to.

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

## The side panel sends a query, IDs and a change

*Where:* `internal/appcore/categorize.go`, `cmd/finex/frontend/categorize.js` · *Updated:* 2026-11-27

The categorize screen has a review queue on the left and, on the right, a Category field, a Labels field, a Similar search (contains or exact, about 200 ms after typing stops) and an "only uncategorized" box. Every match is listed. Categorized rows are dimmed and start unticked. Rows already exported carry an "in Spendee" mark.

Apply sends the search text and mode, the IDs of the ticked rows that are visible, the category, the labels and the remember flag. It sends no row data. Go re-runs the search, re-checks every ID and writes (see "Apply refuses stale or empty requests"). Afterwards the page re-reads the queue, the rules and the search from Go, so the table reflects what is stored. Blank Similar text never reaches Go: the page shows no matches.

**Why:** the page's lists can be old. Passing only IDs and the query keeps the ledger the one authority on what a row is.

## Exported rows: the change is made, and the message says so

*Where:* `internal/appcore/categorize.go` · *Updated:* 2026-11-27

`Apply` returns `Rows changed: N.` and, when some changed rows were already exported, adds ` M of them are already in Spendee; change them there too.` The ledger changes either way. The wording avoids plurals ("1 rows").

**Why:** Spendee has no import update, so an exported row's new category has to be edited there by hand.

## A new category enters the list only through "Add to list"

*Where:* `internal/appcore/categorize.go`, `cmd/finex/frontend/categorize.js` · *Updated:* 2026-11-27

The Category field suggests the user's own list. A name that is not in the list disables Apply and shows an "Add to list" button. That button is the only way a new name gets in from this screen; `AddCategory` trims the name and refuses a blank or repeated one. Go refuses a category outside the list in `Apply` too.

**Why:** free typing on each apply would fill the list with typos ("Grocries"), and each one becomes a new category in Spendee.

# finex rule suggestions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use the repo skill `finex-waves` to execute this plan wave by wave. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Categorize suggests broad "contains" rules learned from the user's own categorized rows. The user can dismiss a suggestion for good, and is offered the cleanup of older rules a new rule makes redundant.

**Architecture:** `internal/categorize` computes suggestions and redundancy from the ledger on every call, so they can't go stale. `internal/ledger` stores only dismissals, in one new table (migration 12). appcore wraps them for the page, and every write runs in `c.atomic`. The page adds a collapsible "Suggested rules · N" section on Categorize that fills the existing search form.

**Tech Stack:** Go 1.26, stdlib, `modernc.org/sqlite` (already in go.mod); TypeScript page (`tsc`, `node --test`).

**Spec:** `docs/superpowers/specs/2026-12-14-rule-suggestions-design.md` (binding). Layout and import direction: `docs/architecture.md`.

## Global Constraints

- **Dependencies:** CLAUDE.md's list only. Nobody touches `go.mod` or `package.json`. No AI and no network.
- **Defect checklist** (CLAUDE.md): no real values anywhere; every check can fail; an empty pattern or category matches nothing and is refused; Go re-checks everything the page sends.
- **Real data:** synthetic values only (`SAMPLE …` descriptions, round amounts).
- **Schema:** migrations are append-only. This plan's is **12**, and it only creates a table.
- **Spec values:** minimum **3** agreeing rows; runs of **1–3** words; at most **20** suggestions; a word with no letters is dropped and breaks a run; `Transfer` (`ledger.TransferCategory`) is never evidence and never suggested; patterns are uppercase, joined by one space.
- **All or nothing:** dismiss, restore and redundant removal each run in `c.atomic`, and removal re-runs the rules there. Errors reach the page as Go's raw text.
- **UI:** the look follows `DESIGN.md`. Errors are toasts with Go's first line. Text from Go goes in via `textContent`. Every × and button has an aria-label.
- **TDD:** RED output goes in the report before the implementation. Each agent runs its own packages' tests, `go vet ./...` and `gofmt -l internal cmd`, plus `npm test` for page work.
- **Reuse:** every brief has a Reuse list and every report a Reuse section (CLAUDE.md).
- **Changelog:**
  - T1 writes `docs/changelog/categorization.md` (suggestions, redundancy) and `ledger.md` (migration 12, dismissals).
  - T2 writes `app.md`.
- **Architecture:** T1 adds the dismissals table to `docs/architecture.md` if it lists tables. T2 updates the page module list if it changes.
- **Git:** each task commits on its worktree branch from `feat/rule-suggestions`. Commit messages end with the session's attribution line.

## Review Focus

1. **Descriptions with odd spacing or punctuation** ("SAMPLE  COFFEE", "SAMPLE-COFFEE #12"). Expected: Agree and Catch equal what the saved rule would really match (`ledger.Contains`). Test: `TestSuggestCountsWithRealMatcher` (T1).
2. **A disagreeing row.** Expected:
   - set by hand in another category: the word isn't suggested;
   - kept by an existing longer rule: the word is suggested, and the row is listed under Kept.

   Test: `TestSuggestExceptions` (T1).
3. **A stale redundant-removal request** (the older rule's labels changed, it gained an amount bound, or the id belongs to another rule). Expected: refused, nothing removed. Test: `TestRemoveRedundantRefusesStale` (T1).
4. **Dismissing a broad word.** Expected: that pair is gone; a narrower suggestion it covered now shows; restoring brings it back. Test: `TestSuggestAfterDismiss` (T1).
5. **Too little evidence.** Fewer than 3 rows, only uncategorized rows, or only Transfer rows. Expected: no suggestion. Test: `TestSuggestNeedsEvidence` (T1).

---

### Task 1: Suggestions, dismissals and redundancy in Go (`internal/ledger`, `internal/categorize`) (opus)

**Files:**
- Modify: `internal/ledger/ledger.go` (migration 12)
- Create: `internal/ledger/dismissals.go`, `internal/ledger/dismissals_test.go`
- Create: `internal/categorize/suggest.go`, `internal/categorize/suggest_test.go`

**Interfaces:**
- Produces (ledger):
  - `type Dismissal struct { Pattern, Category string }`
  - `func (l *Ledger) Dismiss(d Dismissal) error`: trims both, uppercases Pattern, and refuses a blank one. A repeat is a no-op.
  - `func (l *Ledger) Undismiss(d Dismissal) error`: the same normalising; removing an absent pair is a no-op.
  - `func (l *Ledger) Dismissals() ([]Dismissal, error)`: sorted by Pattern, then Category; non-nil.
- Produces (categorize):
  - `const MinRows = 3`, `const MaxSuggestions = 20`
  - `type Kept struct { Rule string; Rows int }`: Rule is the outranking rule's pattern.
  - `type Suggestion struct { Pattern, Category string; Agree, Catch int; Kept []Kept }`: Kept is non-nil.
  - `func Suggest(led *ledger.Ledger) ([]Suggestion, error)`: the spec's steps 1–8 in "How suggestions are found", plus the dismissal drop. Non-nil.
  - `func Redundant(led *ledger.Ledger, ruleID int64) ([]ledger.Rule, error)`: the older rules the given `contains` rule makes redundant, under the spec's four conditions. Empty for an exact rule or an unknown id; refuses id 0.
  - `func RemoveRedundant(led *ledger.Ledger, ruleID int64, ids []int64) error`: refuses empty ids and any id not in `Redundant(led, ruleID)` at call time (error names the rule's pattern), then removes them. The caller runs it inside `c.atomic`, which re-runs the rules.

- [ ] **Step 1: Write the failing tests** with synthetic rows. Build ledgers with `ledgertest` helpers; search before adding one.
  - `TestDismissals`: Dismiss `{" sample coffee ", "Food & Drinks"}`, then `Dismissals()` == `[{"SAMPLE COFFEE", "Food & Drinks"}]`. A repeat Dismiss is still one row. Blank pattern or category errors. Undismiss empties it.
  - `TestSuggestFindsSharedWord`: the spec's worked example (3 COFFEE rows in Food & Drinks, 1 pharmacy row in Health, 1 uncategorized "SAMPLE COFFEE #7 TORONTO") gives exactly `[{Pattern: "COFFEE", Category: "Food & Drinks", Agree: 3, Catch: 1, Kept: []}]`.
  - `TestSuggestCountsWithRealMatcher`: "SAMPLE  COFFEE" (two spaces) and "SAMPLE-COFFEE" don't count toward "SAMPLE COFFEE"; "COFFEE" matches all of them.
  - `TestSuggestExceptions`: 3 Food & Drinks COFFEE rows plus 1 "SAMPLE COFFEE BEANS" row set by an existing rule "SAMPLE COFFEE BEANS" → Groceries gives COFFEE with `Kept: [{"SAMPLE COFFEE BEANS", 1}]`. The same row set by hand to Groceries instead gives no COFFEE suggestion.
  - `TestSuggestNeedsEvidence`: 2 agreeing rows give none; 3 uncategorized give none; 3 Transfer rows give none; 3 rows already covered by a rule with that category give none.
  - `TestSuggestAfterDismiss`: 3 "SAMPLE COFFEE" rows and 1 "MAPLE COFFEE" row, all Food & Drinks, show COFFEE only. Dismissing COFFEE shows "SAMPLE COFFEE"; Undismiss shows COFFEE again.
  - `TestSuggestOrderAndCap`: ordered by Catch, then Agree, then Pattern; never more than 20.
  - `TestRedundant`: new rule COFFEE → Food & Drinks with labels [Cafe]; older rules:
    - "SAMPLE COFFEE" → Food & Drinks with [cafe]: redundant;
    - "SAMPLE COFFEE" with [Other]: not;
    - "SAMPLE COFFEE" with an amount bound: not;
    - "SAMPLE COFFEE" → Groceries: not;
    - exact "SAMPLE COFFEE BAR" → Food & Drinks: redundant.
  - `TestRemoveRedundantRefusesStale`: an id not redundant, an id of the rule itself, and empty ids are each refused with the rules unchanged; a redundant id is removed.
- [ ] **Step 2: Run** `go test ./internal/ledger ./internal/categorize -run 'Dismiss|Suggest|Redundant' -count=1`. Expected: FAIL to compile (undefined). Put the output in the report.
- [ ] **Step 3: Implement** migration 12, `CREATE TABLE dismissed_suggestions (pattern TEXT NOT NULL CHECK (pattern <> ''), category TEXT NOT NULL CHECK (category <> ''), PRIMARY KEY (pattern, category))`, and the functions above.
  - "Outranks" means earlier in `ledger.Rules()` order. Compare the candidate as a `contains` rule with no bound against each existing rule.
  - Rows come from categorize's own `rows`. A row "set by a rule" has `RuleID != 0`.
- [ ] **Step 4: Run** `go test ./internal/... -count=1`, `go vet ./...` and `gofmt -l internal cmd`. Expected: all pass, and the migration test still reads an old ledger.
- [ ] **Step 5: Changelog and commit.**

### Task 2: appcore, bindings and the Categorize page (sonnet, wave 2)

**Files:**
- Modify: `internal/appcore/categorize.go`, its tests, `cmd/finex/categorize.go`, `cmd/finex/frontend/src/{categorize.ts,categorize-state.ts,categorize-state.test.ts,api.d.ts}`, `categorize.css`, the regenerated `models.d.ts`

**Interfaces:**
- Consumes: T1's `categorize.Suggest`, `Redundant`, `RemoveRedundant` and `ledger.Dismiss`, `Undismiss`, `Dismissals`.
- Produces:
  - `type KeptView struct { Rule string; Rows int }`
  - `type SuggestionView struct { Pattern, Category string; Agree, Catch int; Kept []KeptView }`
  - `type DismissalView struct { Pattern, Category string }`
  - `func (c *Core) Suggestions() ([]SuggestionView, error)`
  - `func (c *Core) Dismissed() ([]DismissalView, error)`
  - `func (c *Core) DismissSuggestion(pattern, category string) error`
  - `func (c *Core) RestoreSuggestion(pattern, category string) error`
  - `func (c *Core) RemoveRedundant(ruleID int64, ids []int64) error`
  - `ApplyView` gains `RuleID int64` and `Redundant []RuleView` (non-nil; filled from `categorize.Redundant` when a rule was saved).
  - Matching `App` bindings.

- [ ] **Step 1: Write the failing tests.**
  - appcore: `TestSuggestionsAndDismiss` (one suggestion; dismissed; listed in Dismissed; restored); `TestApplyOffersRedundant` (Apply with Remember on COFFEE returns `RuleID` and `Redundant` listing the older "SAMPLE COFFEE" rule); `TestRemoveRedundantKeepsCategories` (removal leaves every row's category unchanged and credits those rows to the new rule); `TestEmptyListsAreNotNil` (extend the existing test).
  - page (`categorize-state.test.ts`):
    - `suggestionLine(s)` gives `"COFFEE" → Food & Drinks · 3 rows agree · would also catch 1 uncategorized`;
    - with Kept, it appends ` · 1 exception kept by rule "SAMPLE COFFEE BEANS"`, using `count` for plurals;
    - `redundantText(pattern, rules)` gives `COFFEE now covers 2 rules with the same category: SAMPLE COFFEE, MAPLE COFFEE BAR`.
- [ ] **Step 2: Run** the RED (`go test ./internal/appcore -run 'Suggest|Redundant' -count=1`, `npm test`). Report it.
- [ ] **Step 3: Implement.**
  - **Section:** a `<details>` "Suggested rules · N" beside "Rules · N". It holds one line per suggestion, a × per line (aria-label `Dismiss suggestion <pattern>`), the empty text from the spec, and a nested "Dismissed · N" list with Restore buttons.
  - **Clicking a line:** sets the description mode to contains, the text to the pattern and the Category field to the category; clears labels and the amount condition; runs the search.
  - **After Apply:** when `Redundant` is non-empty, show the redundant text with **Remove them** and **Keep**, using the shared confirm box (`confirm.ts`). Remove calls `RemoveRedundant`, then refreshes rules and suggestions. Refresh suggestions after every Apply, dismiss and restore.
  - Regenerate the models.
- [ ] **Step 4: Run** `go test ./... -count=1`, `go vet ./...`, `gofmt -l internal cmd`, and `npm run build && npm test` in `cmd/finex/frontend`. Expected: all pass.
- [ ] **Step 5: Changelog and commit.**

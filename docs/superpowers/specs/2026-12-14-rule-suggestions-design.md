# Rule suggestions — design

**Status:** approved in chat, 2026-12-14. Short design (a small feature).

## Why

Writing a rule per merchant is slow, and narrow rules miss new shops. The user wants broader rules: a word like COFFEE that reliably means one category becomes one rule, "contains COFFEE → Food & Drinks", which also catches shops not yet seen. finex should find those words from the user's own categorizing and offer them. The user then trims words in the Description field to broaden one further.

## Goals

- Suggest "contains" rules whose words the user's history backs: at least **3** categorized rows contain them, and every such row is in the same category.
- Show each suggestion's evidence: how many rows agree, and how many uncategorized rows it would catch now.
- Clicking a suggestion fills Categorize's existing form, so the user trims and previews with the live match list and saves with Apply plus "Remember as rule".

## Non-goals and anti-goals

- **No AI and no network.** Everything is computed from the ledger. A local model was considered and declined; it could later cover words with no history.
- No new rule type or rule editor. Suggestions are ordinary `contains` rules saved the existing way.
- **Never** suggest a word that any categorized row puts in another category. A suggestion that would mis-file rows the user has already sorted is a failure, even if it catches more.
- Never suggest the `Transfer` category (pairing owns it).

## Approaches

- **A. Shared opening words:** the leading words the descriptions have in common. Simple, but misses a shared word mid-description ("JOE'S COFFEE", "MAPLE COFFEE BAR").
- **B. Any shared run of 1–3 words anywhere (chosen):** finds the broad word directly, which is the user's COFFEE example. It needs tidying (below) to keep the list short.

The user picked B.

## How suggestions are found

Worked example: rows "SAMPLE COFFEE #12 TORONTO", "SAMPLE COFFEE #40 OTTAWA" and "MAPLE COFFEE BAR TORONTO" are Food & Drinks, and "SAMPLE PHARMACY TORONTO" is Health. TORONTO and SAMPLE fail (they appear in two categories), SAMPLE COFFEE and MAPLE COFFEE BAR fail (fewer than 3 rows), and COFFEE passes (3 rows, all Food & Drinks).

1. **Evidence** is every row with a category other than `Transfer`, exported or not.
2. **Words:** split each description on whitespace, ignoring case. A word with no letters is dropped and breaks a run: standalone numbers like `12`, `#12`, `0423` and dates like `12/03`. A word with letters keeps its digits, so `7-ELEVEN` and `A1` stay whole.
3. **Candidates:** every run of 1–3 consecutive kept words, joined by one space, uppercased.
4. **Counts use the real matcher.** A candidate's rows are the evidence rows that `ledger.Contains` matches with that pattern. So the count is exactly what the saved rule would catch: a run split by a dropped word, or by double spaces in the raw text, counts only rows it really matches.
5. **Keep** a candidate when it has at least 3 rows, all in one category, not counting **kept exceptions**. A kept exception is a row in another category whose category comes from an existing rule that outranks the candidate in `ledger.Rules()` order (exact, or a longer pattern). That rule keeps winning the row after the new rule is saved, so the row can't be mis-filed. A row in another category that was set by hand, or by a rule the candidate would outrank, blocks the candidate: it means the word isn't reliable for future rows.
6. **Drop** a candidate when:
   - the user dismissed that pattern and category (see Dismissing);
   - a kept, undismissed candidate with a shorter pattern catches a superset of its rows in the same category (COFFEE beats SAMPLE COFFEE; once COFFEE is dismissed, SAMPLE COFFEE can show);
   - another kept, undismissed candidate in the same category catches exactly the same rows (agreeing and uncategorized) and has a longer pattern. Of TIM, HORTONS and TIM HORTONS over the same rows, only TIM HORTONS shows; the user trims it from there. A candidate that catches strictly more rows is a different suggestion, and the superset rule above applies to it;
   - or every row it catches, uncategorized ones included, already gets that category from an existing rule.
7. **Catch count:** the uncategorized, unexported rows (Categorize's queue) the pattern matches.
8. **Order:** catch count first, then agreeing rows, then pattern A–Z. Show at most 20.

## Page

- A collapsible **"Suggested rules · N"** section on Categorize, next to the existing "Rules · N".
- One line per suggestion: `"COFFEE" → Food & Drinks · 3 rows agree · would also catch 1 uncategorized`. The catch part is left out when it is 0.
- At first only suggestions that would catch an uncategorized row show, and the section count is theirs. "Show N more that catch nothing new" reveals the rest (amended 2026-12-14 at the user's request).
- **Clicking a line** fills Description (contains, with the pattern) and Category, clears labels and the amount condition, and runs the search, so the match list shows what it catches.
- Apply with "Remember as rule" saves it. The list refreshes after any Apply, so a saved suggestion disappears.
- A suggestion with kept exceptions says so: `"COFFEE" → Food & Drinks · 10 rows agree · 1 exception kept by rule "SAMPLE COFFEE BEANS"`.
- Each line has a **Dismiss** button (×, labelled "Dismiss suggestion COFFEE"), and the line goes at once.
- An empty list shows one line: "No suggestions yet. They appear once 3 or more categorized rows share a word."

## Dismissing

- **What is stored:** a dismissal is the pair (pattern, category), in uppercase. It's stored in the ledger, in a new table from migration **12**, so it survives restarts and is in every backup. Dismissing COFFEE → Food & Drinks hides only that pair:
  - COFFEE → Groceries could still appear if the history changes;
  - a longer pattern COFFEE used to cover (SAMPLE COFFEE) can now show.
- **Undo:** the section ends with "Dismissed · N". Expanding it lists the dismissed pairs, each with **Restore**, which deletes the stored pair.
- **Clearing:** Start over clears dismissals with everything else.
- **Validation:** Go refuses a blank pattern or category. A repeat dismissal is a no-op. A dismissal needn't match a current suggestion, since the page may be stale; it simply hides that pair from then on.
- **Saving a rule** for the same pattern needs no dismissal: an existing rule already hides it (step 6).

## Overlap with older rules

Today the most specific rule wins (`ledger.Rules()` order), and rows set by hand never change. So a new broad rule never overrides an older, longer rule, whatever its category (see kept exceptions above). The remaining overlap is **redundant older rules**.

After Apply with "Remember as rule" saves a `contains` rule, finex lists the older rules the new one makes redundant, and offers to remove them all in one step:

```
COFFEE now covers 2 rules with the same category:
  SAMPLE COFFEE, MAPLE COFFEE BAR      [Remove them]  [Keep]
```

An older rule is redundant only when removing it changes nothing:
- the same category;
- its labels are all in the new rule's labels (ignoring case);
- no amount bound;
- its pattern contains the new rule's pattern, ignoring case. Every row it matches is then matched by the new rule.

This holds for both modes, since an exact pattern containing the word also contains it as a substring.

- **Remove them** deletes those rules and re-checks every row with the rules, in one transaction (all or nothing, like every rule write). Nothing changes category. A row the removed rule set is now credited to the new rule.
- **Keep** leaves them.

Go re-checks redundancy at removal time. It refuses a rule that is no longer redundant, so a stale page can't delete a rule that matters. The offer appears whether or not the rule came from a suggestion.

## Left to the builder

- Where the computation lives: `internal/categorize` is the natural home, next to `Search` and `Usage`, with an appcore method and page binding.
- Its name and exact types.
- The tests, built from synthetic rows like the worked example.
- Whether "no other category" ignores rows the user later recategorized: no, every current category counts.

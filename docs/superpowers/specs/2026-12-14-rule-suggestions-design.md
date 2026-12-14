# Rule suggestions — design

**Status:** draft for approval, 2026-12-14. Short design (a small feature).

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
5. **Keep** a candidate when it has at least 3 rows, all in one category.
6. **Drop** a candidate when:
   - a kept candidate with a shorter pattern catches a superset of its rows in the same category (COFFEE beats SAMPLE COFFEE);
   - or every row it catches, uncategorized ones included, already gets that category from an existing rule.
7. **Catch count:** the uncategorized, unexported rows (Categorize's queue) the pattern matches.
8. **Order:** catch count first, then agreeing rows, then pattern A–Z. Show at most 20.

## Page

- A collapsible **"Suggested rules · N"** section on Categorize, next to the existing "Rules · N".
- One line per suggestion: `"COFFEE" → Food & Drinks · 3 rows agree · would also catch 1 uncategorized`.
- **Clicking a line** fills Description (contains, with the pattern) and Category, clears labels and the amount condition, and runs the search, so the match list shows what it catches.
- Apply with "Remember as rule" saves it. The list refreshes after any Apply, so a saved suggestion disappears.
- An empty list shows one line: "No suggestions yet. They appear once 3 or more categorized rows share a word."

## Left to the builder

- Where the computation lives: `internal/categorize` is the natural home, next to `Search` and `Usage`, with an appcore method and page binding.
- Its name and exact types.
- The tests, built from synthetic rows like the worked example.
- Whether "no other category" ignores rows the user later recategorized: no, every current category counts.

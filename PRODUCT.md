# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

A Windows desktop app: Wails v2 renders a plain HTML/CSS/JS page in WebView2. The design language is the app's own, not native Windows controls.

## Users

The builder first. They track their money in Spendee across several banks and want every Spendee wallet to match its bank to the cent. Later it will be released, so a stranger with their own banks and their own categories must be able to set it up without the builder's context.

## Product Purpose

finex turns bank statements into import CSVs for Spendee or YNAB, one per wallet, and proves each one is right before it goes in. It also saves one spreadsheet CSV of every wallet. Success means the budgeting app's balance equals the bank's balance after every import, no transaction is skipped, merged or imported twice, and the user can tell at a glance which months are still missing.

## Positioning

The budgeting apps' own bank sync and plain CSV converters stop at moving rows. finex checks the bank's printed balances: opening + rows = closing for every statement, and each statement continues the last one. It remembers what was already exported, because the budgeting apps don't dedupe imports. A wallet that doesn't add up can't be exported.

## Operating Context

- **The monthly catch-up**, after statements post, takes 15–30 minutes:
  1. Download statements from each bank's site.
  2. Drop them on the Files screen and check each card balances.
  3. Commit them.
  4. Categorize the new rows, using rules learned from earlier choices.
  5. Export each wallet's CSV and import it into the budgeting app by hand.
  6. Check that the app shows the bank's balance, then Confirm.
- **The backfill:** a one-time import of years of history. The app guides the user to the statements still missing.
- **Inputs:**
  - RBC chequing (QBO), and RBC Visa (PDF only)
  - Simplii, and its credit card
  - Wealthsimple
  - Wise multi-currency balance CSVs, one per currency
  - Amex Cobalt (PDF only)
  - File names can hint at the account and period; manual entry covers gibberish names.
- **Output:** Spendee's or YNAB's CSV import (the user picks one in Settings), one wallet at a time, through the app's column-mapping screen; plus one spreadsheet CSV of every wallet.

## Capabilities and Constraints

- **Fully offline:** no network at runtime and no account sign-ins. Data lives in `finex.db` (SQLite) in the data folder chosen at install, with backups taken before every export is confirmed.
- **Money is exact:** integer minor units, per-currency decimals, and signs where positive means into the wallet.
- **Setup is the user's own:** accounts, wallet names in the budgeting app, match hints, and a category list that starts empty. No default categories.
- **Terms:**
  - wallet: a wallet or account in the budgeting app, one per account and currency
  - statement
  - commit: store a statement in the ledger
  - export and confirm: record what went into the budgeting app
  - rule: remembered categorization
  - balanced / doesn't add up
- **Undecided:** packaging and installer (plan 6); the backfill guide UI (plan 5).

## Brand Commitments

- The name is finex. It's not final; nothing else is binding yet.
- It gets its own look, not vid-to-gif's style, built with the same level of care (the user, 2026-11-27).

## Evidence on Hand

- Real statements exist only outside the repo, in `FINEX_PRIVATE_SAMPLES`.
- Every screenshot, fixture, mockup and doc uses synthetic names, amounts and account numbers. Never show or invent real figures.
- There are no testimonials, users or metrics; don't fabricate any.

## Product Principles

1. **Proof before action.** Show the balance check before anything is committed or exported. A check that passed with nothing to check is a failure.
2. **Nothing twice, nothing lost.** Every row is accounted for: exported once, or visibly waiting.
3. **The user stays in charge.** finex never guesses an ambiguous account or category. It asks, and remembers the answer as a rule.
4. **Explain, don't scold.** Every problem says what doesn't match, by how much, and what to do next, in plain words.
5. **Private by default.** Nothing leaves the machine, and logs never hold amounts, names or account numbers.

## Accessibility & Inclusion

WCAG 2.1 AA: contrast, a visible focus ring, full keyboard use, and labelled controls. Amounts use tabular figures. Status is never shown by colour alone.

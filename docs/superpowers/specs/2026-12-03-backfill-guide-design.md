# Backfill guide: design

Date: 2026-12-03. Implements the spec's "Backfill guide" and "Backfill start and opening balances" sections (`2026-11-26-spendee-consolidator-design.md`). Plan 5.

## Intent

Backfilling years of statements should be a guided loop, not guesswork. Per wallet, the app says which statement to fetch next and which ones are missing, until the wallet's history is complete.

## Scope

- In: the next statement to fetch, the missing-statement list, and three user decisions: "this is the first statement", "the bank has nothing older" and "this one is unavailable".
- Out, until a real need: inactive wallets (they wait for the EQ parser), manual entry for investment wallets, and filename hints (these would need a hook in every parser).

## Approaches

1. **Compute on each visit; store only decisions (picked).** The list is derived from the stored statements every time the Wallets screen loads, so it can never go stale.
2. Store the list, as the spec's wording suggests. This needs syncing on every ingest, removal and Start over, and gains nothing.

## Design

- **Package `internal/backfill`** (operations layer, reads `ledger`). One entry point: `Guide(led, account, today) (Guide, error)`. `Guide` holds the next prompt and the missing list. It names no institution.
- **Cadence:**
  - **Monthly:** the account has at least two statements, none overlap, and each spans 35 days or fewer.
  - **Range:** otherwise (QBO, Wise, Wealthsimple activities).
  - **One statement:** treated as monthly if it spans 35 days or fewer, else as a range.
  - **Expected periods** step one month at a time from a known statement's To, with the day of the month clamped. Example: closes the 5th, so the next one runs from the 6th to the 5th of the following month.
- **Next to fetch:** "Earliest so far covers <From> to <To>. Add the statement before it (ending about <From−1>)." For a range account, the wording asks for a date range ending about <From−1>. There is no prompt when any of these holds:
  - the earliest From is on or before the account's Start;
  - the user marked the earliest statement "first statement";
  - the user marked the earliest statement "nothing older".
- **First-statement offer:** shown only when the earliest statement's Opening is $0.00. It asks: "Opening balance is $0.00. Is this the first statement since the account opened?" with two buttons, [Yes, this is the start] and [No, keep going back]. "Nothing older" is always offered. "Nothing older" changes no money logic, because the earliest Opening is already the opening-balance row.
- **Missing list:**
  - **Monthly:** every expected period that falls between two stored statements but isn't stored, plus those from the newest To up to today. A period is counted only once it has ended, plus 7 days of grace.
  - **Range:** each gap of more than one day between consecutive statements, and the time from the newest To to today when that is over 31 days.
  - **Start date:** when the account has one, expected periods before it are not listed.
  - **Unavailable:** periods the user marked unavailable are left out. A chain break across one still needs the existing accept-with-note, so the gap is never silent.
- **Storage:** migration 10 adds `backfill_marks(account_id, kind, statement_id, from, to)`. `kind` is `first`, `no-older` or `unavailable`.
  - `first` and `no-older` are tied to a statement: they count only while that statement is the account's earliest. Adding an older statement makes them moot, and they don't need deleting.
  - `unavailable` holds the period's dates.
  - Removing an account deletes its marks.
  - Every write is all or nothing.
- **appcore:** `WalletView` gains `Next string` and `Missing int`. `WalletDetailView` gains `Missing []MissingView{From, To, Unavailable}` and the offers for the earliest statement. New methods:
  - `MarkFirstStatement(accountID, statementID)`
  - `MarkNothingOlder(accountID, statementID)`
  - `MarkUnavailable(accountID, from, to)`
  - `UnmarkUnavailable(...)`

  Go re-checks every argument (the page is untrusted). For example, it refuses an unavailable mark for a period that isn't on the list.
- **Page:** the Wallets list shows the Next line under each wallet and an "N missing" pill. The wallet view has a "Missing statements" section, with a Mark unavailable / Undo button on each row, and the two stop buttons under the earliest statement.

## Left to the builder

The exact wording of the status sentences, and the layout details within the existing Wallets look.

## Added: edit a transaction from the wallet screen

The user asked for this on 2026-12-03, outside the guide's scope. It goes in plan 5 as its own task.

- **What can be edited.** In the wallet view's transaction list, a row can be edited for its category and labels only. Amount, date and description stay as printed: they prove the statement balances, and rules and dedupe read the description.
- **Which rows.** Only rows not in Spendee: no batch, and not held in a saved, unconfirmed export. Go refuses every other row. The page shows no Edit control for them and says why.
- **How it saves.** It reuses the same path as the Categorize screen's Apply. A manual edit clears the row's rule_id. Pairing's existing rule applies: giving one side of an automatic pair another category undoes the pair. It is one transaction, all or nothing.
- **Labels (my call).** This form sets the row's exact label list, so a label can be removed here. Apply, by contrast, only adds labels. This is an explicit edit of one row, so removing a label loses no data by surprise.

## Added: a new wallet from a statement

The user asked for this on 2026-12-03. It goes in plan 5 as its own task.

- **Today.** A dropped statement that matches no account sits on Files as "Needs an account" with nothing to pick. The user has to fill in Setup's account form by hand.
- **Files button.** A "Needs an account" statement with no candidates gets a **New wallet from this statement** button.
- **Setup list.** Setup gets a short **Statements waiting for an account** list. It is drawn by the same card code as Files and carries the same button. Its hint says a statement can be dropped there too, since drops are window-wide and already reach the one ingest path. It lists only files still waiting, so nothing shows twice once a file has an account.
- **The prefilled form.** Both buttons open Setup's account form, filled in from the statement:
  - **Institution, kind and format:** from the parser that read it.
  - **Currency:** from the statement.
  - **Match:** the account identifier the parser read.
  - **Wallet name:** a suggestion the user can change.
  - **Start:** blank.

  The values come from Go (a new `AccountDraft(fileID, index)`), never from the page's copy of the file. Saving goes through the existing `SaveAccount` and all its checks.
- **After saving.** Every pending file is matched again against the accounts, so the waiting statement moves on to its balance check without being dropped again. That re-match runs in Go after any account save, not only from this form.
- **Out of scope.** Creating a wallet with no account form shown, and filling in several wallets from one multi-account file in one step. Each statement in such a file gets its own button.

# Backfill

## The guide is derived; only decisions are stored

*Where:* `internal/backfill` · *Updated:* 2026-12-08

`backfill.For(led, account, today)` works out an account's guide from its stored statements on every call: the cadence, the next statement to fetch (the one before the earliest, ending about the earliest From − 1 day; asked for only when the account has a Start date, since without one nothing says earlier statements exist), why it stops going back, and the missing periods, oldest first. The only stored state is the user's marks (`ledger.BackfillMark`): "first statement" and "nothing older" on a statement, and "unavailable" on a period. `today` is passed in, never read from the clock. A mirrored account, or one with no statements, gets a zero `Guide`.

- **Stopping:** a first or no-older mark stops the guide only while it names the earliest statement; adding an older statement makes it moot without deleting it. Otherwise the guide stops once the account is exported and the earliest From is on or before the first export's anchor (`Exported`), or when the earliest From is no more than 3 days after the account's Start (`AtStart`). Periods before the earliest are listed only when Start is set and the guide hasn't stopped.
- **Exported accounts:** a missing period that ends before the first export's anchor is dropped. Ingest refuses a statement with new rows before that anchor, since the wallet's starting amount, recorded with the first export, already counts them, so the guide never asks for what can't be added. The stop has no mark and no "Keep going back".
- **No Start date:** `Next` is nil, so no prompt and no first or no-older offer; gaps and the periods after the newest are still listed. A first or no-older mark stops the guide as before.
- **First-statement offer:** `Next.OfferFirst` is set only when the earliest statement prints an Opening of exactly 0.
- **Unavailable:** a missing period whose dates exactly match an unavailable mark stays listed with `Unavailable` set, so the hole is never silent. A mark that matches no current period is ignored.

**Why:** a stored list would need syncing on every ingest, account removal and Start edit, and could go stale. Deriving it costs three reads per account (statements, marks, export anchor). The wallet view reuses the guide its wallets-list row was built from.

## Cadence and expected periods

*Where:* `internal/backfill` · *Updated:* 2026-12-05

An account is **monthly** when, in From order, each statement starts on or after the previous one's last day and spans 35 days or fewer, so statements sharing a boundary day stay monthly; otherwise it is a **range** account (QBO, Wise, Wealthsimple activities downloads).

- **Monthly:** expected periods step one month from a stored statement. The period after one ending on day D runs from D+1 to day D of the next month, clamped to that month's length; the day stays anchored to the statement the step started from, so a 31st gives Jan 31, Feb 28/29, Mar 31. A statement ending on its month's last day anchors to the month end, so a Feb 28 close is followed by Mar 31. Stepping back mirrors this from the earliest From, anchored on that From's day, so from a From on the 29th to 31st the February boundary falls a day early (Jan 31 back to Feb 27, Mar 31 back to Feb 28 and Mar 30). Listed: periods between two stored statements (the last one trimmed to end the day before the later statement), periods after the newest once due, and periods back to Start.
- **Range:** in From order, coverage runs to the latest To seen so far, so overlapping or nested downloads leave no gap. A longer gap is listed, as is the time from Start to the earliest From. The time from the newest To to today is listed once due; it ends today, so it moves daily and is not markable.

**Why:** nothing in a statement says how the bank cuts them, so cadence is inferred. Calendar-month statements are the common case behind the month-end anchor; a card closing on the 30th or 28th sees its trailing and between-gap periods end a day late (30th) or on the 31st (28th) whenever its newest stored statement ends on the last day of a month shorter than 31 days. Counts stay right; only those labels are off.

## Tolerance constants

*Where:* `internal/backfill/backfill.go` · *Updated:* 2026-12-05

- **35 days:** the longest statement that counts as monthly; a month plus a few days of close-date drift.
- **3 days:** a gap this short or shorter between statements, or between Start and the earliest statement, is not missing, since close dates shift by a day or two around weekends and holidays (Mar 6 – Apr 5 then Apr 9 – May 5 reports nothing; a start on Apr 10 lists Apr 6 – Apr 9). An earliest From up to 3 days after Start counts as reaching Start.
- **7 days:** a monthly period is due once 7 days past its To, the time a bank takes to publish a statement.
- **31 days:** a range account's tail is due once its newest To is more than 31 days old, so a monthly download habit doesn't nag.

**Why:** without these, ordinary bank behaviour would show as missing statements.

## Setup: mark an account as mirrored

*Where:* `cmd/finex/frontend/src/setup.ts`, `setup-state.ts` · *Updated:* 2026-11-30

The account form has a "No statements (mirrored)" checkbox. Checked, the form sets Kind to `mirrored`, turns Institution into free text, and hides Formats and Match; `formFor` clears both. Unchecking resets Kind and keeps Institution only if it names a supported institution. The page does not re-check what `SaveAccount` enforces (no Formats on a mirrored account); Go's error shows as a toast.

**Why:** a mirrored account has no statements, so a parser choice has no meaning there and an institution list would not cover a cash jar or a friend's wallet.

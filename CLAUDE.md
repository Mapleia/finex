# finex

finex is a Windows desktop app (Go, Wails v2, SQLite) that ingests bank statements, checks them against balance proofs, and exports import files for budgeting apps (Spendee, YNAB) and a spreadsheet CSV of every account. Design: `docs/superpowers/specs/2026-11-26-spendee-consolidator-design.md`.

Layout and import direction: `docs/architecture.md`. Follow it.

## The main session is the project manager

- Delegate implementation to right-sized agents. Code large tasks never in the main session.
- Have agents write the progress ledger, the changelog entries and plan edits, so the main context stays small.
- Review each agent's output before accepting it. Reject work that adds unapproved modules.
- Specs and plans live in `docs/superpowers/specs/` and `docs/superpowers/plans/`. Execute a plan wave by wave with the `finex-waves` skill (`.claude/skills/finex-waves/`), not superpowers:subagent-driven-development.
- Requests outside a plan:
  - A small change (page-only, one or two files) is done in the main session, test-first, with no agent.
  - A larger one goes to one agent in its own worktree.
  - The main session checks the diff, runs the full suite and rebuilds `dist/finex.exe` before the user tries it.

## Parallel waves

- Run tasks that share no files in parallel, each in its own git worktree.
- The main session merges the reviewed branches.

## Review setup

- One reviewer per wave, reading the combined diff, on a mid-tier model (sonnet), even for money or ledger waves. It checks spec compliance and quality by hand, including test overlap: tests that repeat coverage another test already gives, table rows that exercise no new branch, and copied setup a package helper already covers. Its findings are collected in the plan's ledger file.
- Opus reviews once per plan, at the final whole-branch review, with every collected finding in hand. Be conservative with opus reviews.
- Run the `code-review` (high) and `ponytail:ponytail-review` skills once, at the final whole-branch review. Use max or ultra only when the user asks.
- A one-line fix gets no separate re-review; the next wave's reviewer checks it.
- **Not spawning more review agents is deliberate.** The user decided it to save tokens. Don't add agents that skills or defaults suggest:
  - no per-task reviewer;
  - no re-review after each fix;
  - no fix-loop rounds;
  - no review agent for a change outside a plan.
  
  When a skill's process disagrees, these rules win, and the main session doesn't treat the missing reviews as a gap to fill.

## Tests

- Each agent runs its own package's tests.
- The main session runs the full suite once per merge: `go test ./...`, and `npm test` in `cmd/finex/frontend` for the page.
- Private-sample tests run only at the final review. They read `FINEX_PRIVATE_SAMPLES` (the real statements folder) and `FINEX_PDFTOTEXT` (the `pdftotext` binary).

## Model per task

Name the model in every agent brief.

- Cheap model: mechanical work.
- Standard model: integration.
- Most capable model: money paths, parsers, the ledger and design.

## Dependencies

Only these are allowed:

- Go standard library
- `golang.org/x/*`
- `modernc.org/sqlite`
- `github.com/wailsapp/wails/v2`
- xpdf `pdftotext` 4.06, pinned by sha256
- `github.com/tc-hib/go-winres` v0.3.3 (build-time, via `go run` in `go generate`; not in go.mod)
- `typescript` (npm, dev-only compiler, pinned in package-lock.json)
- WiX 6.0.2 with `WixToolset.UI.wixext` and `WixToolset.Util.wixext` 6.0.2 (build-time, for the MSI; a dotnet global tool, not in go.mod)
- GitHub Actions `actions/checkout`, `actions/setup-go` and `actions/setup-node`, pinned by commit SHA (the release workflow only)

Ask the user in chat before adding anything else. Briefs point here instead of repeating the list. The policy is recorded in `docs/changelog/build.md`.

## Code

- Write code a human can read and maintain: a doc comment on every exported identifier, Effective Go naming, `gofmt` and `go vet` clean.
- Keep comments concise: say what the code does or why, in plain words, in as few lines as it takes. Leave out filler, restating the code, and wordy or flowery language. The same goes for changelog entries and reports.
- Name packages for what they hold. Create no `util` or `common` package.
- Write it once. Before adding a helper (code or test), search the repo for one that does the job and extend it instead of adding a near-copy. A function two packages need lives in the lowest package that owns its concept. Reviews flag duplicates.
- Every brief has a "Reuse" list naming the existing helpers that the task's area already has. Every report has a "Reuse" section: what was reused, and for each new helper, the search run and why nothing fit.
- Work test-first. The agent captures the RED output before writing the implementation and shows it in its report.

## Changelog and debugging

- Every agent adds or rewrites entries in its area's file under `docs/changelog/`: [`docs/changelog/README.md`](docs/changelog/README.md). Don't read the whole file: grep its headings and read only the entries you touch. An entry records a decision and its reason; leave out detail the code already shows.
- Diagnosed problems go in `docs/debugging/<area>.md`: [`docs/debugging/README.md`](docs/debugging/README.md). Look there first when an area misbehaves.
- An agent whose work changes the layout, import graph, data flow or state updates `docs/architecture.md` in the same branch. Each brief names the sections that agent owns, so parallel agents never edit the same section.
- Each entry stands alone and states what is true now. When a decision is overridden, rewrite the entry; never write "was X, now Y".
- When reviewing, check that entries are standalone and describe the current state.

## Defect checklist

Briefs point to this checklist; every review checks it.

- Real personal or financial values appear nowhere: code, tests, fixtures, docs and comments use synthetic values.
- Every check can fail. A check that passes when nothing was checked is a bug.
- An empty ID or field matches nothing. Reject it before it reaches a query or a comparison.
- Re-check in Go any state that crosses the page boundary. The page is untrusted.

## Real data

- Real statements stay outside the repo, in the folder `FINEX_PRIVATE_SAMPLES` points to.
- Print only file names from them. Amounts, account numbers, names and descriptions stay out of output, logs, commits and notes.

## Git

- Commit only on feature or worktree branches.
- Merge to `main` only when the user agrees.
- The remote is `origin` (github.com/Mapleia/finex). Push only when the user asks.

---
name: finex-waves
description: Use when executing a finex implementation plan (docs/superpowers/plans/*). It runs the plan's tasks as parallel agent waves in worktrees, with one review per wave and one final review set. Use it instead of superpowers:subagent-driven-development and superpowers:executing-plans in this repo.
---

# finex waves

How this repo executes a plan. CLAUDE.md is the authority for the rules; this skill is the procedure. The main session is the project manager: it writes briefs, dispatches, merges, runs the full suite and talks to the user. It doesn't implement plan tasks, though small items outside a plan are fine.

Scripts live in this skill's `scripts/` folder. Run them with bash from the repo root:

- `brief PLAN N`: writes `.superpowers/sdd/<plan>/constraints.md` (once) and `task-N-brief.md` (a pointer to CLAUDE.md and the constraints, then the task text). It prints the brief's path.
- `wave-diff PLAN WAVE BASE [HEAD]`: writes `wave-WAVE-review.diff` (commits, stat, `git diff -U5`) and prints its path.

## Setup

1. Work on the plan's feature branch, never on `main`.
2. The workspace is `.superpowers/sdd/<plan>/` (git-ignored). If `progress.md` exists, read it and `git log` before anything else, and resume from there; never re-dispatch a task the ledger marks done.
3. Otherwise create `progress.md`. Its first line names the plan. Then add a preflight table: which files each task touches, and the overlaps. Tasks with no shared files run in the same wave. Record every judgment call as `Ruling: <decision> — <why> — <cost if wrong>`.

## Each wave

1. **Briefs:** run `brief PLAN N` for each task in the wave.
2. **Worktrees:** create one per task from the feature branch, with `git worktree add .claude/worktrees/<plan>-tN -b <plan>/tN <feature-branch>`.
3. **Dispatch** every task in the wave in parallel, in the background, on the model the plan names. Each prompt holds only:
   - one line on where the task fits;
   - the worktree path, with "work only there";
   - the brief path ("your requirements, with exact values");
   - interfaces or decisions from earlier waves that the brief can't know;
   - the build commands it needs;
   - "no subagents";
   - "commit on your branch; end the message with the attribution line";
   - the report path `task-N-report.md`, which must contain the RED output, the GREEN summary, a Reuse section, rulings and concerns;
   - return only the status, commits, a one-line test summary and concerns.

   Log each dispatch in `progress.md`.
4. **Collect:** as each report lands, copy its concerns into `wave-W-findings.md`. Don't read whole reports into the main context unless a status isn't DONE.
5. **Merge** each branch into the feature branch with `--no-ff`. Resolve conflicts yourself, since they are small. Run the full suite once:
   - `go vet ./...` and `gofmt -l internal cmd`
   - `go test ./... -count=1`
   - in `cmd/finex/frontend`: `npm run build` and `npm test`
6. **Review:** one sonnet agent per wave. Give it the paths to the `wave-diff` package, the findings file, the briefs and the reports. It checks:
   - spec compliance against the briefs and the plan's spec;
   - quality: readable, write it once, Reuse;
   - test overlap: repeated coverage, table rows with no new branch, copied setup;
   - the CLAUDE.md defect checklist;
   - changelog entries are standalone and current;
   - `docs/architecture.md` matches.

   It does not re-run tests. It writes `wave-W-review.md` with findings ranked Critical, Important or Minor, each with file:line, and appends them to the findings file. A wave that only fixes the previous wave's findings needs no review of its own; the next reviewer covers it.
7. **Fix:** one agent, sonnet (opus if a finding touches ledger or money logic), works in its own worktree. It fixes every finding it agrees with, test-first where behaviour changes, and writes `wave-W-fix-report.md`, which says, for each finding, fixed or not and why. Merge, then run the suite. A one-line fix gets no re-review.
8. **Ledger:** record `Wave W: merged <base7>..<head7>, review <n> findings, fixed <m>`. Then remove the wave's worktrees and branches.

## After the last wave

1. **Opus review:** one opus whole-branch review, with the `wave-diff` package from the plan's base and every findings file. It writes `final-review.md`.
2. **Skill reviews:** run the `code-review` skill (high) and `ponytail:ponytail-review` on the branch, once each. Use max or ultra only if the user asks.
3. **One fix wave** for everything accepted. Rejected findings get a ruling in `progress.md`.
4. **Full suite with private samples**, which also covers the real-ledger migration:

   ```
   FINEX_PRIVATE_SAMPLES='C:\Users\kaede\Documents\BankStatements' FINEX_PDFTOTEXT='C:\Program Files\xpdf-tools-win-4.06\bin64\pdftotext.exe' go test ./... -count=1
   ```

5. **Report to the user and ask** before merging to `main`. Push only when asked.

## Never

- Review per task, or loop on fixes with re-reviews.
- Paste a report, diff or plan into a dispatch. Hand over file paths.
- Let an agent read the whole plan; it reads its brief.
- Let an agent spawn reviewers or helpers.

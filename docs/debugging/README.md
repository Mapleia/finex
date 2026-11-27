# Debugging notes

Problems that were diagnosed, one file per area, named like the changelog's (`parsers.md`, `ledger.md`, …). Look here first when something in that area misbehaves. Create a file the first time its area gets an entry.

## Writing an entry

```markdown
## <Symptom as a user or test sees it>

*Where:* `internal/parsers/rbcvisa` · *Updated:* 2026-11-26

**Symptom:** what was observed (error text, wrong total, failing test name).
**Cause:** the verified root cause.
**Fix:** what fixed it, and the test that now guards it.
**If it comes back:** where to look first.
```

Rules:

- Record a cause only once it's verified. An open problem goes under a heading that ends in "(open)", with what has been ruled out.
- Each entry stands on its own, and states what is true now. If a later finding changes the cause, rewrite the entry; don't append "update:" notes.
- **Never include real statement data.** Describe the shape ("a row whose amount and balance are on one line"), not the values.

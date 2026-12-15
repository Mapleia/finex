# Ingest folder, known-row check and Open statement

Status: draft for approval, 2026-12-15.

## Intent

The user downloads statements straight into one folder and wants finex to pick them up without being asked. A statement that needs a decision should be quick to check against the original file.

A re-downloaded statement once looked like a normal Balanced card and left an empty statement in a wallet. Nobody could have caught it before committing, so the protection has to come from checks, not from the click.

## Goals

- Statements saved in the chosen folder appear in finex by themselves.
- A statement is committed without a click only when nothing is left for the user to judge.
- Every card says, before commit, how many of its rows the wallet already has.
- The original file opens from the card, and from the statement in its wallet.

## Non-goals

- Running while finex is closed. Files that arrived meanwhile are picked up at the next start.
- Moving, renaming, deleting or copying the user's files.
- Subfolders, or more than one folder.
- Showing the PDF inside finex.
- Exporting automatically.

## Approaches

**How far it goes without a click**

| Approach | Trade-off |
|---|---|
| Fill the list only | One more click per batch. The click catches nothing the checks miss. |
| **Commit under strict rules (chosen)** | Closest to the request. A mistake can go unnoticed longer, so it is announced, marked and removable. |

**How the file opens**

| Approach | Trade-off |
|---|---|
| **The user's normal viewer (chosen)** | Small, works for every file type, keeps the viewer's search and zoom. It is a second window. |
| WebView2's PDF viewer inside finex | One window, and zip entries could open. It needs a split layout, isolation from a page that can change the ledger, and blocked links. PDFs only. |

**How the folder is watched** (builder's call): look at it every 5 seconds. Windows change notifications can drop events and still need a full look at start, so they add code without removing any.

## 1. Rows the wallet already has

Each statement on a Files card is compared with its wallet before commit, with the same test the ledger uses when it stores rows.

| Rows already stored | Card |
|---|---|
| None | Nothing extra |
| Some | `2 of 14 rows are already in this wallet.` |
| All | Warning: `All 4 rows are already in this wallet. Committing would add an empty statement.` |

- Bulk commit leaves out a file with an "all" statement and says so. It can still be committed on its own.
- The count follows the chosen account, and is refreshed after each commit, like the card's other checks.
- The same-period refusal stays as it is.

## 2. Open statement

- A button on each Files card whose file was read from disk, and on each committed statement in the wallet view that has a stored location.
- The ledger stores each committed file's path and zip entry name from now on. Files committed earlier have none and show no button.
- The page sends an ID or SHA, never a path. Go looks the path up and opens it only when its extension is one finex reads and its bytes still match the SHA.
- A file inside a zip: Explorer opens with the zip selected.
- A missing file: an error toast naming the last known path. A changed file: an error toast saying it has changed since finex read it.

## 3. Ingest folder

### Settings › App › Files

- **Statement folder:** the path, with Choose folder and Stop using this folder. Off until one is chosen.
- **Commit statements that pass every check:** a switch, shown once a folder is chosen, on by default.

### Picking files up

- finex looks at start and every 5 seconds while open, at the top level of the folder, for the file types it reads and `.zip`.
- A file is read once its size and modified time are the same on two looks in a row, so a download in progress is left alone.
- finex remembers the content (SHA) of every file it has picked up. A remembered file is never picked up again, so a discarded file stays discarded and a removed statement doesn't come straight back. The user can still add it by hand.
- A file already in the ledger or in the list is remembered and skipped without a card.
- A file finex doesn't recognise gets no card. The Files screen shows `2 files in the statement folder weren't recognised.`, which lists their names when opened. They are tried again at each start, so a version that adds a bank finds them.
- A file that can't be opened is tried again at the next look.
- If the folder is missing, the Files screen and Settings say so in one line and finex keeps looking. No repeated toasts.

### Files already there

Every file in the folder when it is chosen goes to the list and waits, however clean it is. So does a file recognised only after an upgrade. Choosing another folder starts this again for the files in it.

### Committing without a click

A later arrival is committed only if every statement in the file passes every rule:

1. Its account number identifies exactly one wallet.
2. The file gives its period.
3. The bank printed an opening and a closing balance, and the rows add up to them.
4. Its period shares no day with a statement already in that wallet, or with another file waiting in the list for it.
5. It has rows, and at least one is new.
6. It is not refused by any existing check.

Otherwise the file waits, and its card says why: `Waiting for you: its dates overlap a statement already in this wallet.`

- The commit is the ordinary one, with rules and pairing in the same transaction. Files are handled one at a time, so each is checked against the one before.
- A failed commit leaves the file in the list with the error.

### Telling the user

- One toast per look: `3 statements committed from your folder. 1 is waiting for you.`
- The card, and the statement in its wallet, say `Added automatically`.
- Remove undoes it until its rows are exported.

Start over forgets the folder, the switch and the remembered files with everything else.

## Evidence for the overlap rule

Checked against the user's sample statements: no two statements of one account with different periods overlapped. One pair had the same period, most likely a repeat download. RBC Visa had 11 statements. RBC chequing, Wise and Simplii Visa had one file per account, so downloads with user-chosen dates are untested; if they overlap they wait.

## Constraints

- No new dependencies and no network use.
- The page is untrusted: Go owns the folder, the rules and the paths.
- Real statement values stay out of tests, docs and logs. The debug log may name files and the rule that held one back.

## Left to the builder

Table layout, the shared function for rules 1 to 6, and how names are shown for unrecognised files.

## Testing

- Each rule has a test in which it alone holds a file back.
- The original bug: a copy with different bytes and dates one day off is held back, and nothing is stored.
- Files present when the folder is chosen wait; a later arrival commits; a discarded or removed file isn't picked up again.
- A growing file isn't read. A missing folder recovers when it returns.
- Opening refuses an unknown ID, a changed file and a file type finex doesn't read.
- Migration of a real ledger copy keeps every statement, with no location for old files.

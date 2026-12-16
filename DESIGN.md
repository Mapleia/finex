---
name: finex
description: The audited statement. White sheets with black rules on a light ground, where a closing balance is ruled off only when the arithmetic proves it.
colors:
  ground: "#E9EBE8"
  sheet: "#FFFFFF"
  ink: "#111111"
  ink-hover: "#333333"
  on-ink: "#FFFFFF"
  muted: "#575757"
  line: "#CFCFCF"
  control: "#767676"
  hover: "#F1F2F0"
  selection: "#D9DDE3"
  mark: "#F3E2A9"
  proof: "#0B5D4B"
  error: "#B00020"
  warn: "#7A4A00"
typography:
  mark:
    fontFamily: "Bahnschrift, Segoe UI, sans-serif"
    fontSize: "22px"
    fontWeight: 700
    lineHeight: 1
  headline:
    fontFamily: "Bahnschrift, Segoe UI, sans-serif"
    fontSize: "22px"
    fontWeight: 600
    lineHeight: 1.2
  title:
    fontFamily: "Bahnschrift, Segoe UI, sans-serif"
    fontSize: "15px"
    fontWeight: 600
    lineHeight: 1.2
  tab:
    fontFamily: "Bahnschrift, Segoe UI, sans-serif"
    fontSize: "15px"
    fontWeight: 500
    lineHeight: 1.2
  tag:
    fontFamily: "Bahnschrift, Segoe UI, sans-serif"
    fontSize: "12px"
    fontWeight: 600
    lineHeight: 1.4
  body:
    fontFamily: "Segoe UI Variable Text, Segoe UI, system-ui, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.45
    fontFeature: "tnum, lnum"
  small:
    fontFamily: "Segoe UI Variable Text, Segoe UI, system-ui, sans-serif"
    fontSize: "12px"
    fontWeight: 400
    lineHeight: 1.45
rounded:
  control: "2px"
rules:
  sheet-top: "2px solid ink"
  table-head: "1.5px solid ink"
  row: "1px solid line"
  total-above: "1px solid currentColor"
  total-below: "4px double currentColor"
spacing:
  page: "16px"
  sheet: "16px 16px 24px"
  card: "16px"
  gap: "16px"
  space-1: "4px"
  space-2: "8px"
  space-3: "12px"
  space-4: "16px"
  space-section: "24px"
  measure: "1000px"
---

# finex design

## World

finex looks like an audited financial statement. Each screen is a white sheet with a black rule across its top, laid on a pale grey ground. Figures sit in a right-hand column. A total gets a single rule above and a double rule below, the accountant's mark that a figure is final.

That convention is finex's promise in print form. finex proves opening + rows = closing before anything is committed or exported, so the page rules a figure off only when Go has proven it.

This is an Operate surface for a monthly 15 to 30 minute task done at a desk. The tool should fade into the task: system fonts, one green, black and white, and no decoration that doesn't carry state.

## Colour

The strategy is restrained: ink on white, plus one colour per meaning.

- **Ground** `#E9EBE8` sits behind the sheets. **Sheet** `#FFFFFF` holds every screen and every file card.
- **Ink** `#111111` covers text, rules and the primary button. **Muted** `#575757` is for secondary text and working lines.
- **Proof** `#0B5D4B` is the only green, kept for proven states: Balanced, Committed and ready.
- **Error** `#B00020` marks Doesn't add up, Refused, Error and red wallets, and the Off by total.
- **Warn** `#7A4A00` marks needs-input states, duplicates, uncategorized wallets and the banner.
- **Control** `#767676` draws form-control borders and the dashed drop zone, and meets 3:1 on white.

`contrast.test.ts` checks every text and background pair in `styles.css` at 4.5:1, and control borders and the focus ring at 3:1. It fails on a pair below its minimum or on a missing token. Both themes are checked.

The hex values here are the light theme's. `styles.css` holds each token's dark value beside it: near-black ground and sheets, off-white ink, and lighter proof, error and warn colours with the same meanings. The page follows Windows unless Settings › App says otherwise.

## Type

- **Bahnschrift** names things: the mark, headings, tabs, table headers and status tags.
- **Segoe UI Variable Text** carries everything else.
- Both ship with Windows, so nothing is bundled and nothing loads from the network.
- The body sets `tabular-nums lining-nums`, so every amount lines up in its column.
- The scale is fixed, set as `:root` variables and used for every font size: `--text-h1` 22px (the mark and screen heading), `--text-h2` 15px (every other heading, the tabs and the × glyphs), `--text-body` 14px (body and table headers), `--text-sm` 12px (small text and tags).

## Spacing

One scale, set as `:root` variables in `styles.css`. Every margin, padding and gap uses these variables and no raw px; `src/dev/scale.test.ts` fails on a raw px in a spacing or font declaration outside `:root`. Borders, radii, layout widths and heights, and line heights are not part of the scale. A repeated declaration is a shared class in `styles.css` (`.hint`, `.small`, `.empty-line`, `.check`, `.buttons`, `.spaced`, `.group`, `.link-button`, `.row-button`), so a screen's stylesheet holds only its own layout.

- `--space-1` 4px: inside a control group, label to hint, meta to description.
- `--space-2` 8px: between controls, row padding, a heading to its content.
- `--space-3` 12px: between fields, under a group's rule.
- `--space-4` 16px: the page margin, card padding and card gap.
- `--space-section` 24px: between groups on a sheet. Every screen uses it for "a new group starts", with the rule doing the separating.
- `--measure` 1000px: the one content cap. A sheet always spans the window; content that reads as a column (tables, Transfers lines, the wallet view) is capped at the measure. Only Categorize's two panes use the full width.

Text that reads as static sits on the sheet's content edge: a table's first and last cell have no side padding, and an empty-list line has none. Rows with a hover or selection fill keep an 8px inset so the fill has room. A line that can be empty (an error line) takes no space while empty, so a screen's first element is always 18px under the sheet's rule.

## Rules

Rules are the main material, and each weight has one job.

- **2px ink:** the top of a sheet or file card, and under the title bar.
- **1.5px ink:** under a table header, and around buttons and status tags.
- **1px line:** between table rows and between statements on a card.
- **The total:** a single 1px rule above and a 4px double rule below, both in `currentColor`.

## The arithmetic stack

A statement's figures are a short schedule (`sums.ts`, `.sums`). It appears on a Files card, in the Wallets statement detail and under each statement in the wallet view. Go supplies every figure as text, and the page does no money maths. A line shows only when its value is non-empty.

1. Opening
2. In, *n* rows
3. Out, *n* rows
4. The bottom line, which depends on the state:
   - **Proven** (Go's row sum is present and equal to the printed closing): the total is "Closing, as printed", in ink.
   - **Doesn't add up** (Go sends `OffBy`): the working lines "Closing, from rows" and "Closing, as printed" (muted) come first, then the total "Off by", in the error colour.
   - **Can't be checked** (no row sum): "Closing, as printed" is an ordinary line with no rules. Nothing proven, nothing ruled.

Both totals have the same geometry: rule weights, spacing and width are identical. Only the colour and the label change. State never depends on colour alone: the label ("Off by" or "Closing, as printed") and the status tag carry it.

## Status tags

- **Shape:** a tag is rectangular, uses 12px Bahnschrift, and has a 1.5px border.
- **Colour:** proof and warn tags are outlined in their colour. Error tags are filled, with white text. Balanced is proof, Doesn't add up is error, and Accepted (the user accepted the statement, whatever was wrong with it) is warn: it is not green, because the problem is still there.
- **Words:** the tag's words always name the state.
- **Files card position:** the tag sits in the card's top-right corner, in the same place on every card. The header is a grid of `minmax(0, 1fr) auto`, with the tag aligned to the start. A long file name or parser line wraps inside its own column and never moves the tag.
- **Reading:** a file still being read shows a card with its name and a "Reading…" tag, and no actions.
- **Files card account:** a one-statement file names its settled account on the parser line (`Amex PDF · Wallet (account)`), not in the statement box. While the account is being picked, or the file has several statements, each statement shows its own account.
- **Wallets position:** the state tag lives in a fixed-width State column.
- **Wallet view position:** the wallet's state tag and each statement's Balanced, Accepted or Doesn't add up tag sit top-right in a `minmax(0, 1fr) auto` header grid, like a Files card.

## Components

- **Title bar:** the white bar holds the `finex` mark and the screen tabs, in workflow order: Files, Transfers, Categorize, Wallets, Settings. The app opens on Wallets. The current tab has a 3px ink underline, and a 2px ink rule closes the bar. The page has no footer.
- **Buttons:**
  - Default buttons are outlined: 1.5px ink border on white, 2px radius, 30px minimum height.
  - Each panel has one primary button, solid ink with white text: Commit (or Commit anyway on a red file), Add wallet or Save changes, Save, Apply, Accept, Save file and I imported it into <app>.
  - On hover, a default button takes the hover fill and the primary turns `#333333`. Disabled buttons drop to 45% opacity.
- **Fields:** a 1px control-grey border on white with a 2px radius. A select's border turns ink on hover.
- **Form grid:** a short form of single-line fields sits on a three-column grid, `max-content minmax(0, 22em) auto`. Labels go in the first column in semibold body type, fields fill the second at one width, and a row's own control (a button or a select that belongs to that field) goes in the third. Categorize uses it for Category, Labels and Description; a one-line muted hint may sit under a field in the field column. A checkbox puts its box before its words.
- **Empty lists:** an empty queue, table or rule list shows one muted line that says what the emptiness means or what to do next, never a bare header.
- **Toasts:** a problem the user can fix shows as a toast (`toast.ts`) with the error's own message, first line only. Focus moves to a field only when the page knows which one, such as the field just changed; it never guesses from the message text. Each toast is a white box with a 2px top rule (ink, or the error colour for errors) and a soft shadow, stacked in the bottom-right corner, 16px from the edges. The newest toast is at the bottom; when one arrives or closes, the others slide (180ms, ease-out) to their new place, and jump there under reduced motion. A toast closes after 6 seconds or on its ×. Error toasts use `role="alert"`, and others are polite. Messages are shown as Go wrote them, never reworded. Failures that are not about a field, such as boot, a missing pdftotext or a load error, stay inline.
- **Tips:** an explanation that never changes (`tips.ts`, `.tip-note`, `.tip-help`, `.tip-pop`). Until dismissed it is a muted-fill box with the text and a plain Got it button. After that it is its short label with a muted underlined "(?)" button, named "About <label>", that opens the text in a native popover: white, 1px ink border, `--shadow`, at most 28em wide, below the button. Settings › Tips has "Show tips again". Changing text (counts, empty states) is a plain `.hint`, never a tip.
- **Chip field:** a multi-value field (`chips.ts`) where typed text becomes 1.5px ink-outlined chips in Bahnschrift. Each chip has an × named "Remove label <name>".
  - **Adding:** Enter or a comma turns the text into a chip, and Backspace on an empty input removes the last chip. A blank or a repeat of an existing chip (ignoring case) adds nothing.
  - **Suggestions:** the list drops below the field as an ARIA combobox: arrow keys move, Enter picks and Esc closes. Suggestions come in order: prefix matches, then other matches, then near-duplicates.
  - **Near-duplicates:** text that nearly repeats a known value prompts "Use '<known>'?", with Use and Keep mine, in a warn-bordered box. Text equal to a known value ignoring case takes the known spelling.
- **In-page confirm:** a destructive action asks in the page, never in `window.confirm` (`confirm.ts`, `.confirm-box`). A box opens at the item with the question, an optional muted note, then the primary action button and Cancel. Cancel has focus first, Esc cancels, and focus returns to the button that opened it. Unpair, a wallet's Remove wallet and the Labels step's Delete all use it. A wallet view's Remove wallet shows its box on its own row under the header.
- **Confirm dialog:** an action that empties data asks in a modal (`confirmDialog`, `.dialog`): a native `<dialog>` with a 1.5px ink border, a `--shadow` and a dimmed backdrop, a Bahnschrift title, the facts, then a red confirm button and Cancel. Cancel has focus first, Esc cancels, and focus returns to the button that opened it. Start over and Reset export history use it.
- **Danger button:** `button.danger`, solid `--error` with white text, hover `--error-hover`. For an action that destroys data.
- **Side tabs:** `.side-tabs` (`side-tabs.ts`): a left column of text tabs in 15px Bahnschrift, the chosen one in ink with a 3px ink bar at its left and the hover fill, the others muted; the panel sits to its right. Under 640px the column becomes a row above the panel, the bar moving below each tab. Settings uses it.
- **Review queue:** Categorize's queue is one `<details>` per wallet, in order of first appearance, each summary reading "Wallet · N" in 15px Bahnschrift. Groups start open, and a collapsed one stays collapsed while the queue reloads.
- **Match highlight:** the part of a description a search matched is a `<mark>` on the mark token (`#F3E2A9`), keeping the row's text colour.
- **Focus:** a 2px ink outline, offset 2px, on everything that takes keyboard focus.
- **Drop zone:** a dashed control-grey border on white. While a file is held over it, the border turns solid ink.
- **Errors:** error text uses the error colour. Load errors in a status line take a 1.5px error border. The banner has a 1.5px warn border on white.
- **Tables:** Bahnschrift headers sit over a 1.5px ink rule, with hairlines between rows. Amounts use `.num`, right-aligned and tabular.
- **Wallets list:** Wallets holds every wallet feature. An Add wallet primary button sits under the heading and opens the account form (the stacked form, 480px wide) in place above the list; Cancel or Save closes it. Beside it, a plain "Export all for a spreadsheet" button saves every wallet's rows as one CSV. Each row ends with Edit then Export; Edit opens the same form, filled with that wallet, in the same place. Under the form, "Statements waiting for an account" lists each statement no wallet fits, with its New wallet from this statement button, and is absent when none waits.
- **Budgeting app (Settings):** a labelled select, "Export files for", chooses the format; a one-line hint and a plain "Reset export history" button under it open the confirm dialog.
- **Wallet view:** clicking a wallet's name (a button styled as a link) replaces the list with that wallet's sheet. "← Wallets" or Esc goes back, and focus moves to the heading on the way in and to the name's button on the way out. Under the heading, two checkboxes, "Only not exported" and "Only uncategorized", hide rows and nothing else. Edit wallet and Remove wallet sit beside the heading; Edit opens the same account form, filled in, under the header, and Remove asks in-page, then returns to the list. Each statement is a block under a 1px rule: a "From to To · file" header with its tag, a table (Date, Description, Category · Labels, Exported: the export date, or "Not yet" in muted text, then Amount and a fixed-width Edit column), then the arithmetic stack, whose right edge sits on the Amount column's right edge (inset by the Edit column's width, `--edit-col`). Every block shares one column grid. An accepted statement keeps any "Off by" total it has and shows its acceptance note under the stack in muted 12px text. An uncategorized row says "Uncategorized" in the warn colour. Empty states are one muted line: "No statements yet." or "No rows match the filters." An empty Wallets list is one muted line, "No wallets yet.", with no header, under the Add wallet button.
- **Transfers screen (Out | How | In):** one grid is shared by every line: Out, How in the gutter, In, then a 6.5em action cell. Money leaving a wallet is always in the Out column and money arriving in the In column, whichever one the row being asked about is on; Go says which side is Out. Under 640px the columns stack in the order Out, How, In and each side carries a small "Out" or "In" label. After the questions and offers, an "Unpaired transfers (N)" group lists each hand-marked Transfer row with no other side: its line, a muted note (the match count, or that no matching row was found), and a foot with "Not a transfer" and, when Go found candidates, "Pair with…", which opens the candidates under the line. The group is absent with none.
  - **Group heading:** an `h2` at 15px with a 1px ink rule under it and a muted 12px hint at the right. Groups run Questions, Waiting for the other side, Paired. Each group shows one muted line when empty, and "Waiting for the other side" is hidden when no mirrored wallet is in play.
  - **Side:** date, wallet and "Exported" (when exported) in 12px muted text over the description; the amount sits at the right, right-aligned and tabular.
  - **How tag:** a pill in the gutter whose words name it: By id, By amount, Confirmed by you, Mirrored; "N candidates" in warn for a question; "Send" in muted. Colour never carries the state alone.
  - **Candidate row:** a whole `label` around a radio. Hover takes the hover fill and the checked row takes the selection fill. A candidate that was a row sent to a mirrored wallet adds "Sent to <wallet>" to its meta line. A question shows one Pair button (primary), "None of these" (plain) and a Remember line: a checkbox, a text field prefilled from the row's description, then "in <wallet> goes to the wallet I pair it with". Nothing is preselected; Pair with no pick toasts "Pick the row it pairs with."
  - **Send slot:** a 1px dashed control-grey box in the empty column, holding a labelled select, a labelled "Contains" field and a Send button, with a muted 12px line saying the choice is remembered as a rule.
  - **Unpair:** a plain button that opens the in-page confirm under the line, with a hover-fill background: a bold question, a muted 12px line saying what happens to each row, then Unpair (primary) and Cancel. Where Go refuses, its sentence stands in the action cell in warn 12px text and the button is absent.
  - **Pair rules:** a `<details>` under the groups. Its summary reads "Pair rules (N)" in 15px Bahnschrift, and its table lists Wallet, Description contains, Goes to and Remove.
- **Settings sheet:** one sheet with side tabs (Categories, Labels, Export, App, Start over); a tab's groups sit under a 2px ink rule (`--rule`) each, except the first: a heading, a control and a muted hint. Debug log has the "Write a debug log" switch (a native checkbox with `role="switch"`, drawn as a track and a square thumb that moves right when on) with the text "On" or "Off" beside it, so the state never rests on colour, and an Open log folder button. Start over, alone on its tab, has a hint and a red Start over button that opens the confirm dialog; the dialog names the backup file it will write. Groups are at most 560px wide, and the heading sits `--space-3` above the first rule.

## Layout

- While files are being read, the Files screen's first line, above the drop zone, is a muted status line: "Reading N of M files…". N is the rows still reading; M is every row read since the line last appeared. It disappears when none is reading.
- The Files screen lays its cards on the ground in a grid of columns at least 360px wide, two across at 800px. A committed card shows only its own count, as plain text: `N already stored` on the `Rows` line, or on a line under the statements when the file has several. Ledger-wide counts (rows categorized, pairs made) go in one toast.
- **Files selection:** cards select as files do in Explorer. A click selects only that card; Ctrl+click toggles one; Shift+click selects the range from the anchor in list order; Ctrl+Shift+click adds the range; Ctrl+A selects all (outside a text field); Esc clears. Space toggles the focused card. A click on a button, select, input, label or link does its own job and leaves the selection alone. The cards are a `role="listbox"` with `aria-multiselectable`, each an option with `aria-selected`. A selected card takes the selection fill and a 4px ink bar on its left edge, so the state is not colour alone. An entry with no ID can't be selected.
- **Bulk bar:** while two or more cards are selected, a white bar with a 2px ink rule sits under the reading line. It reads "N selected", then a muted note, then `Commit N` (primary) and `Discard N`. Each N counts only what the action applies to. Commit takes balanced cards; red cards are left out, because "Commit anyway" is a one-file decision, and the note says so ("2 red files are left out; commit them one at a time."). Discard takes every selected card that isn't reading or committed. A button at 0 is disabled and the note says why. Each runs the cards' own Go call file by file, in list order; a failure doesn't stop the rest. One toast sums up ("Committed 4 files. 2 failed: <first error>"), a second gives the ledger counts for the batch, then the list reloads and the selection clears.
- Every other screen is one sheet. Settings stacks its groups as plain sections, each an h2 over its content, ruled apart: Categories, Labels, Files, Debug log, Start over.
- Screen styles are scoped to their section id. Tokens and shared parts live in `styles.css`.

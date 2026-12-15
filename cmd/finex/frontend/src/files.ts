// The files screen: a drop zone and one card per file. Go keeps each preview;
// the page sends account picks and dates only. Cards select like Explorer's
// files, and with two or more selected a bar commits or discards them one by
// one through the same calls as the cards' buttons.
import { upsertFile, canCommit, canRetry, commitLabel, statusText, needsInput, editsFromForm, commitText, headerAccount, accountLabel, readingLine, none, select, selectAll, prune, bulkPlan, commitNow, sameFile, bulkNote, bulkResult, needsNewWallet, knownText, allKnown, waitingText, folderToast, unrecognisedText, missingText, refreshFiles, planKey } from "./files-state.ts";
import { sumLines, sumsTable } from "./sums.ts";
import { el } from "./dom.ts";
import { waitingStatement, type NewWallet } from "./waiting.ts";
import { toast, toastError, errorText, whileDisabled } from "./toast.ts";
import type { GoApp, On } from "./api.d.ts";
import type { FileView, FolderView, StatementView } from "./models.d.ts";

let App: GoApp;
let list: FileView[] = [];
let cards: HTMLDivElement;
let progress: HTMLParagraphElement;
let batch: string[] = []; // readingLine's batch
let bar: HTMLDivElement;
let missing: HTMLParagraphElement, unrecognised: HTMLDetailsElement; // the statement folder's lines
let sel = none; // selected entry IDs; survives render
let busy = false; // a bulk action is running
let barKey = ""; // planKey of the bar as drawn
let loads = 0; // PendingFiles calls made; only the newest answer is used
const committing = new Set<string>(); // IDs of cards whose Commit is running
let hideCommitted = false; // Go's setting: a committed file leaves the list
let newWallet: NewWallet;

export function mount(section: HTMLElement, app: GoApp, on: On, onNewWallet: NewWallet) {
  App = app;
  newWallet = onNewWallet;
  const pick = el("button", { type: "button", text: "or pick files" });
  pick.addEventListener("click", () => App.PickFiles()); // views arrive as file:prepared
  const zone = el("div", { className: "dropzone" }, el("p", { text: "Drop statements here" }), pick);
  progress = el("p", { className: "hint", role: "status", hidden: true });
  missing = el("p", { className: "error", role: "status", hidden: true });
  unrecognised = el("details", { hidden: true });
  bar = el("div", { className: "bulk", role: "group", "aria-label": "Selected files", hidden: true });
  cards = el("div", { className: "file-cards", role: "listbox", "aria-multiselectable": "true", "aria-label": "Files" });
  section.append(progress, missing, unrecognised, zone, bar, cards);
  document.addEventListener("keydown", (e) => {
    if (section.hidden) return;
    if (e.key === "Escape" && sel.ids.size) {
      sel = none;
      paint();
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "a" && !(e.target as Element).closest("input, textarea, select, [contenteditable]")) {
      e.preventDefault();
      sel = selectAll(sel, order());
      paint();
    }
  });
  on("file:prepared", (view) => sync(upsertFile(list, view)));
  // A card left with a field half-typed didn't take Go's newer view; it does now.
  cards.addEventListener("focusout", (e) => {
    const to = e.relatedTarget as Node | null;
    if (!to || !(e.target as Element).closest(".file-card")?.contains(to)) reload().catch(toastError);
  });
  on("file:notsaved", (msg) => toast(msg, { error: true, stay: true }));
  let close: (() => void) | undefined;
  on("folder:reading", (reading) => {
    close?.();
    close = reading ? toast("Reading new files from your folder…", { stay: true, busy: true }) : undefined;
  });
  on("folder:looked", async (look) => {
    paintFolder(look.Folder);
    const text = folderToast(look);
    if (text) toast(text, { stay: true });
    reload().catch(toastError); // a commit can change Known, Refused and Waiting on other cards
  });
}

// paintFolder shows the statement folder's missing line and its unrecognised files.
function paintFolder(f: FolderView) {
  missing.textContent = missingText(f);
  missing.hidden = !missing.textContent;
  const names = f.Unrecognised ?? [];
  unrecognised.hidden = names.length === 0;
  unrecognised.replaceChildren(el("summary", { className: "small", text: unrecognisedText(names.length) }), el("ul", {}, ...names.map((n) => el("li", { text: n }))));
}

export async function show() {
  hideCommitted = (await App.Boot()).HideCommitted;
  App.StatementFolder().then(paintFolder).catch(toastError); // the list doesn't wait for it
  await reload();
}

// reload reads Go's list and shows it. An answer that lands after a newer call's is dropped,
// and one the list changed under is read again, so it can't undo that change.
async function reload(): Promise<void> {
  const mine = ++loads;
  const before = list;
  const fresh = await App.PendingFiles(); // Go keeps every view that has an ID
  if (mine !== loads) return;
  if (list !== before) return reload();
  sync([...fresh, ...list.filter((v) => !v.ID)]);
}

function replace(old: FileView, view: FileView) {
  const i = list.findIndex((v) => sameFile(v, old));
  if (i < 0) return;
  list = list.map((v, j) => (j === i ? view : v));
  swap(i);
}

// sync shows a list, rebuilding only the cards that changed. A card keeps its
// element, focus and half-typed text when its view is unchanged, when focus is in
// one of its fields, or when its Commit is running; the focusout handler catches
// a field's card up once focus leaves. Focus on a card or its button goes to the
// same one on the rebuilt card.
function sync(next: FileView[]) {
  const old = list;
  const active = document.activeElement as HTMLElement | null;
  const keep = new Set(committing);
  const have = new Map<string, HTMLElement>();
  let focus: { id: string; button: string } | undefined; // the card, or its button by text, to refocus
  for (const c of cards.querySelectorAll<HTMLElement>("[data-id]")) {
    const id = c.dataset.id ?? "";
    have.set(id, c);
    if (!active || !c.contains(active)) continue;
    if (active.matches("input, select, textarea")) keep.add(id);
    else focus = { id, button: active === c ? "" : active.textContent ?? "" };
  }
  list = refreshFiles(old, next, keep);
  const nodes = list.map((v) => (v.ID && old.includes(v) && have.get(v.ID)) || selectable(card(v), v));
  let at = cards.firstElementChild;
  for (const n of nodes) {
    if (n === at) at = at.nextElementSibling;
    else cards.insertBefore(n, at);
  }
  for (const c of [...cards.children]) if (!nodes.includes(c as HTMLElement)) c.remove();
  if (active?.isConnected) {
    if (document.activeElement !== active) active.focus(); // moving a node drops its focus
  } else if (focus) {
    const card = cards.querySelector<HTMLElement>(`[data-id="${CSS.escape(focus.id)}"]`);
    const button = [...(card?.querySelectorAll("button") ?? [])].find((x) => x.textContent === focus!.button && !x.disabled);
    (button ?? card)?.focus();
  }
  refresh();
}

// swap rebuilds list[i]'s card alone; the cards follow list's order.
function swap(i: number) {
  cards.children[i].replaceWith(selectable(card(list[i]), list[i]));
  refresh();
}

// refresh updates the progress line and the selection after the list changes.
function refresh() {
  const r = readingLine(list, batch);
  batch = r.batch;
  progress.textContent = r.line;
  progress.hidden = !r.line;
  sel = prune(sel, order());
  paint();
}

// order is the IDs of the cards that can be selected, in list order.
const order = () => list.filter((v) => v.ID).map((v) => v.ID);

// A click on one of these does its own job and leaves the selection alone.
const OWN_CLICK = "button, select, input, label, a, textarea";

// selectable makes a card an option of the cards' listbox. An entry without an
// ID (one Go doesn't keep) is a disabled option.
function selectable(form: HTMLElement, view: FileView) {
  const id = view.ID;
  form.setAttribute("role", "option");
  if (!id) {
    form.setAttribute("aria-disabled", "true");
    return form;
  }
  form.dataset.id = id;
  form.tabIndex = 0;
  const own = (e: Event) => (e.target as Element).closest(OWN_CLICK);
  form.addEventListener("mousedown", (e) => {
    if (e.shiftKey && !own(e)) e.preventDefault(); // Shift+click is a range, not a text selection
  });
  form.addEventListener("click", (e) => {
    if (own(e) || getSelection()?.toString()) return; // a drag that selected text isn't a pick
    sel = select(sel, order(), id, { ctrl: e.ctrlKey || e.metaKey, shift: e.shiftKey });
    paint();
  });
  form.addEventListener("keydown", (e) => {
    if (e.target !== form) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") { // move focus between options; Space picks
      e.preventDefault();
      const opts = [...cards.querySelectorAll<HTMLElement>("[data-id]")];
      opts[opts.indexOf(form) + (e.key === "ArrowDown" ? 1 : -1)]?.focus();
      return;
    }
    if (e.key !== " ") return;
    e.preventDefault(); // not a page scroll
    sel = select(sel, order(), id, { ctrl: true, shift: false });
    paint();
  });
  return form;
}

// paint shows the selection on the cards and in the bar without rebuilding them,
// so focus and half-filled fields stay.
function paint() {
  for (const c of cards.querySelectorAll<HTMLElement>("[data-id]")) c.setAttribute("aria-selected", String(sel.ids.has(c.dataset.id ?? "")));
  const n = sel.ids.size;
  bar.hidden = n < 2;
  if (n < 2) {
    barKey = "";
    return bar.replaceChildren();
  }
  const plan = bulkPlan(list, sel.ids);
  const key = planKey(plan, n, busy);
  if (key === barKey) return; // as drawn; rebuilding would drop focus from its buttons
  barKey = key;
  const commit = el("button", { type: "button", className: "primary", text: `Commit ${plan.commit.length}`, disabled: busy || !plan.commit.length });
  const discard = el("button", { type: "button", text: `Discard ${plan.discard.length}`, disabled: busy || !plan.discard.length });
  commit.addEventListener("click", () => bulk(true, plan.commit));
  discard.addEventListener("click", () => bulk(false, plan.discard));
  bar.replaceChildren(el("strong", { text: `${n} selected` }), el("span", { className: "hint", text: bulkNote(plan) }), commit, discard);
}

// bulk commits or discards each file in turn through the card's own Go call. It
// reads Go's list again before each commit, since the one before may have stored
// the file's rows. A file that fails doesn't stop the rest. One toast sums the
// batch up, one more the ledger counts; then the list is shown again and the
// selection ends.
async function bulk(commit: boolean, targets: FileView[]) {
  busy = true;
  paint();
  const errors: string[] = [];
  let ok = 0, left = 0, categorized = 0, paired = 0;
  for (const v of targets) {
    try {
      if (commit) {
        const now = commitNow(await App.PendingFiles(), v.ID);
        if (!now) {
          left++;
          continue;
        }
        const done = await App.CommitFile(now.SHA);
        categorized += done.Categorized;
        paired += done.Paired;
      } else {
        await App.DiscardFile(v.ID);
      }
      ok++;
    } catch (err) {
      errors.push(errorText(err));
    }
  }
  busy = false;
  sel = none;
  toast(bulkResult(commit ? "Committed" : "Discarded", ok, errors, left), { error: errors.length > 0 });
  const { ledger } = commitText({ AlreadyKnown: 0, Categorized: categorized, Paired: paired });
  if (ledger) toast(ledger);
  try {
    await show();
  } catch (err) {
    toastError(err);
    paint();
  }
}

function card(view: FileView) {
  const error = el("p", { className: "error", role: "alert" });
  const fail = (err: unknown) => (error.textContent = errorText(err));
  const form = el("form", { className: "file-card" });
  form.addEventListener("submit", (e) => e.preventDefault());
  if (view.Status === "reading") { // Go refuses every action until it is read
    form.append(el("header", {}, el("strong", { className: "name", text: view.Name }), pill(view.Status)));
    return form;
  }

  const account = headerAccount(view); // shown once, in the header, when settled
  form.append(
    el("header", {},
      el("strong", { className: "name", text: view.Name }),
      el("span", { className: "parser hint small", text: [view.Parser, account, view.Auto && "Added automatically"].filter(Boolean).join(" · ") }),
      pill(view.Status)),
  );
  if (view.Message) form.append(el("p", { className: "message", text: view.Message }));
  const waiting = waitingText(view);
  if (waiting) form.append(el("p", { className: "hint", text: waiting }));

  const editable = needsInput(view);
  // AlreadyKnown is per file: on the Rows line of a one-statement file, else on a line of its own.
  const stored = view.Status === "committed" ? commitText(view).stored : "";
  for (const s of view.Statements) form.append(statement(view, s, editable, view.Statements.length === 1 ? stored : "", !account));
  if (stored && view.Statements.length > 1) form.append(el("p", { className: "hint", text: stored }));
  if (editable) {
    form.addEventListener("change", async (e) => {
      // The form has no file inputs, so every value is a string.
      const edits = editsFromForm(view, Object.fromEntries(new FormData(form)) as Record<string, string>);
      try {
        replace(view, await App.EditFile(view.SHA, edits));
      } catch (err) {
        (e.target as HTMLElement).focus(); // the field just changed is the one to fix
        toastError(err);
      }
    });
  }

  const commit = el("button", { type: "button", className: "primary", text: commitLabel(view), disabled: !canCommit(view) });
  commit.addEventListener("click", async () => {
    commit.disabled = true;
    committing.add(view.ID); // a reload leaves this card alone until the answer is in
    try {
      const done = await App.CommitFile(view.SHA);
      const { stored, ledger } = commitText(done);
      if (hideCommitted) { // Go has dropped it; the card's counts go in a toast
        sync(list.filter((v) => !sameFile(v, view)));
        toast([`Committed ${done.Name}.`, stored].filter(Boolean).join(" "));
      } else {
        replace(view, done);
      }
      if (ledger) toast(ledger);
      reload().catch(toastError); // the other cards' Known, Refused and Waiting may have changed
    } catch (err) {
      commit.disabled = false;
      fail(err);
    } finally {
      committing.delete(view.ID);
    }
  });
  const retry = el("button", { type: "button", text: "Retry" });
  retry.addEventListener("click", async () => {
    retry.disabled = true;
    retry.textContent = "Retrying…";
    try {
      replace(view, await App.RetryFile(view.ID));
    } catch (err) {
      retry.disabled = false;
      retry.textContent = "Retry";
      toastError(err);
    }
  });
  const open = el("button", { type: "button", text: "Open statement" });
  open.addEventListener("click", () => whileDisabled(open, () => App.OpenListed(view.ID)));
  const discard = el("button", { type: "button", text: view.ID ? "Discard" : "Dismiss" });
  discard.addEventListener("click", async () => {
    try {
      if (view.ID) await App.DiscardFile(view.ID);
      sync(list.filter((v) => !sameFile(v, view)));
    } catch (err) {
      fail(err);
    }
  });
  form.append(el("div", { className: "buttons spaced" }, ...(view.SHA && view.Status !== "committed" ? [commit] : []), ...(canRetry(view) ? [retry] : []), ...(view.CanOpen ? [open] : []), discard), error);
  return form;
}

function pill(status: string) {
  const p = el("span", { className: "pill", text: statusText(status) });
  p.dataset.status = status;
  return p;
}

function statement(view: FileView, s: StatementView, editable: boolean, stored: string, showAccount: boolean) {
  const box = el("div", { className: "statement" });
  const i = s.Index;

  if (editable && (s.Candidates.length > 1 || !s.AccountID)) {
    const select = el("select", { name: `account-${i}` }, el("option", { value: "", text: "Pick an account" }));
    for (const c of s.Candidates) select.append(el("option", { value: c.ID, text: c.Wallet, selected: c.ID === s.AccountID }));
    box.append(el("label", { className: "check" }, `Account${s.Account ? ` (${s.Account})` : ""}: `, select));
    if (needsNewWallet(view, s)) box.append(waitingStatement(view, s, () => newWallet(view, i)));
  } else if (showAccount) {
    box.append(el("p", { text: `Account: ${accountLabel(s)}` }));
  }

  if (editable && s.NeedsPeriod) {
    box.append(el("label", { className: "check" }, "From ", el("input", { type: "date", name: `from-${i}`, value: s.From })),
      el("label", { className: "check" }, " to ", el("input", { type: "date", name: `to-${i}`, value: s.To })));
  } else {
    box.append(el("p", { text: `Period: ${s.From || "?"} to ${s.To || "?"}` }));
  }

  box.append(el("p", { className: "hint", text:
    `Rows: ${s.Rows}${s.Opening ? "" : " · Opening: not printed"}${s.Closing ? "" : " · Closing: not printed"}${stored ? ` · ${stored}` : ""}` }));
  const known = knownText(view, s);
  if (known) box.append(el("p", { className: allKnown(s) ? "known-all" : "hint", text: known }));
  const lines = sumLines(s);
  if (lines.length) box.append(sumsTable(lines));
  if (s.Problems.length) box.append(el("ul", { className: "problems" }, ...s.Problems.map((p) => el("li", { text: p }))));
  if (s.Refused) box.append(el("p", { className: "refused", text: s.Refused }));
  return box;
}


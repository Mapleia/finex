// The files screen's logic, without the DOM.
import { count } from "./count.ts";
import type { FileView, FolderLook, FolderView, StatementEdit, StatementView } from "./models.d.ts";

const LABELS: Record<string, string> = {
  reading: "Reading…",
  duplicate: "Duplicate",
  unsupported: "Not supported",
  error: "Error",
  "needs-account": "Needs an account",
  "needs-period": "Needs a period",
  refused: "Refused",
  red: "Doesn't add up",
  balanced: "Balanced",
  committed: "Committed",
};

const FIXED = ["committed", "duplicate", "unsupported", "error"];

// upsertFile returns list with view in place of the entry with its ID, else
// of the file with its SHA (a committed file dropped again), else appended. A
// view without an ID (one Go doesn't keep) is always appended.
export function upsertFile(list: FileView[], view: FileView): FileView[] {
  const out = [...list];
  let i = view.ID ? out.findIndex((v) => v.ID === view.ID) : -1;
  if (i < 0 && view.ID && view.SHA) i = out.findIndex((v) => v.SHA === view.SHA);
  if (i >= 0) out[i] = view;
  else out.push(view);
  return out;
}

// refreshFiles is fresh with each view swapped for its old object (so its card
// stays) when that is unchanged or its ID is in keep: a card the user is working
// in, or one whose commit is running. A view without an ID is its own object.
export function refreshFiles(old: FileView[], fresh: FileView[], keep: ReadonlySet<string>): FileView[] {
  return fresh.map((v) => {
    const o = v.ID ? old.find((x) => x.ID === v.ID) : undefined;
    return o && (keep.has(v.ID) || JSON.stringify(o) === JSON.stringify(v)) ? o : v;
  });
}

// readingLine words the Files screen's progress line: "Reading N of M
// files…" while some rows are reading, else "". N counts the rows reading
// now. M counts the batch: the IDs of every row seen reading since the line
// was last empty, so rows that finish still count. It returns the batch to
// pass next time; the caller keeps it.
export function readingLine(views: FileView[], batch: string[]): { line: string; batch: string[] } {
  const now = views.filter((v) => v.Status === "reading").map((v) => v.ID);
  if (!now.length) return { line: "", batch: [] };
  const next = [...new Set([...batch, ...now])];
  return { line: `Reading ${now.length} of ${count(next.length, "file", "files")}…`, batch: next };
}

// canRetry: a file that failed or wasn't recognised can be read again.
export function canRetry(view: FileView): boolean {
  return view.Status === "error" || view.Status === "unsupported";
}

export function canCommit(view: FileView): boolean {
  return view.Status === "red" || view.Status === "balanced";
}

// commitLabel names the commit button; a red file commits with its problems on record.
export const commitLabel = (view: FileView): string => (view.Status === "red" ? "Commit anyway" : "Commit");

// commitText words a commit's outcome. stored belongs on the file's card.
// ledger counts rows across the whole ledger, so it goes in a toast; each
// part is left out when zero, and both are "" when there is nothing to say.
export function commitText(view: Pick<FileView, "AlreadyKnown" | "Categorized" | "Paired">): { stored: string; ledger: string } {
  const parts = [];
  if (view.Categorized > 0) parts.push(`${count(view.Categorized, "row", "rows")} categorized`);
  if (view.Paired > 0) parts.push(`${count(view.Paired, "pair", "pairs")} made`);
  return { stored: view.AlreadyKnown > 0 ? `${view.AlreadyKnown} already stored` : "", ledger: parts.join(", ") };
}

// allKnown: the wallet already has every row of the statement.
export const allKnown = (s: Pick<StatementView, "Rows" | "Known">): boolean => s.Rows > 0 && s.Known === s.Rows;

// knownText tells how many of a statement's rows its wallet already has; "" when
// none, or when the line means nothing (committed, refused, no account).
export function knownText(view: Pick<FileView, "Status">, s: Pick<StatementView, "Rows" | "Known" | "Refused" | "AccountID">): string {
  if (view.Status === "committed" || s.Refused || !s.AccountID || s.Known <= 0) return "";
  if (!allKnown(s)) return `${s.Known} of ${s.Rows} rows ${s.Known === 1 ? "is" : "are"} already in this wallet.`;
  return `${s.Rows === 1 ? "The only row is" : `All ${s.Rows} rows are`} already in this wallet. Committing would add an empty statement.`;
}

// waitingText is a folder file's reason for waiting, as the card's line; "" when it has none.
export const waitingText = (view: Pick<FileView, "Waiting">): string => (view.Waiting ? `Waiting for you: ${view.Waiting}.` : "");

// folderToast is the one toast for a look at the statement folder; "" when it listed and committed nothing.
export function folderToast({ Committed: done, Waiting: wait }: Pick<FolderLook, "Committed" | "Waiting">): string {
  const waiting = `${wait} ${wait === 1 ? "is" : "are"} waiting for you.`;
  if (done > 0) return [`${count(done, "file", "files")} committed from your folder.`, wait > 0 ? waiting : ""].filter(Boolean).join(" ");
  return wait > 0 ? `${count(wait, "file", "files")} from your folder ${wait === 1 ? "is" : "are"} waiting for you.` : "";
}

// unrecognisedText is the Files screen's line for files the folder holds that finex can't read.
export const unrecognisedText = (n: number): string => `${count(n, "file", "files")} in the statement folder ${n === 1 ? "wasn't" : "weren't"} recognised.`;

// missingText is the one line for a statement folder that can't be found; "" when it is found or none is chosen.
export const missingText = (f: Pick<FolderView, "Path" | "Missing">): string => (f.Path && f.Missing ? `The statement folder can't be found: ${f.Path}` : "");

export function statusText(status: string): string {
  return LABELS[status] ?? status;
}

// needsInput: the card shows an account select (several candidates, or none
// picked) or date fields.
export function needsInput(view: FileView): boolean {
  if (FIXED.includes(view.Status)) return false;
  return view.Statements.some((s) => s.Candidates.length > 1 || !s.AccountID || s.NeedsPeriod);
}

// needsNewWallet: the statement waits for an account and none fits it, so only
// a new wallet will do. A statement with candidates is picked from them instead.
export function needsNewWallet(view: Pick<FileView, "Status">, s: Pick<StatementView, "AccountID" | "Candidates">): boolean {
  return view.Status === "needs-account" && !s.AccountID && s.Candidates.length === 0;
}

// accountLabel names a statement's account: its wallet, then the printed account number.
export function accountLabel(s: Pick<StatementView, "Account" | "AccountID" | "Candidates">): string {
  const wallet = s.Candidates.find((c) => c.ID === s.AccountID)?.Wallet ?? s.AccountID;
  return s.Account ? `${wallet} (${s.Account})` : wallet;
}

// headerAccount is the account shown in a one-statement card's header, beside
// the format; "" while the account is still being picked or the file has several statements.
export function headerAccount(view: FileView): string {
  if (view.Statements.length !== 1) return "";
  const s = view.Statements[0];
  if (!s.AccountID || (!FIXED.includes(view.Status) && s.Candidates.length > 1)) return "";
  return accountLabel(s);
}

// editsFromForm turns form values named account-<i>, from-<i> and to-<i>
// into StatementEdits; a missing field keeps the statement's current value.
export function editsFromForm(view: FileView, values: Record<string, string>): StatementEdit[] {
  const get = (name: string, have: string) => (values[name] ?? have).trim();
  return view.Statements.map((s) => ({
    Index: s.Index,
    AccountID: get(`account-${s.Index}`, s.AccountID),
    From: get(`from-${s.Index}`, s.From),
    To: get(`to-${s.Index}`, s.To),
  }));
}

// Multi-select, as in Explorer. A selection is a set of entry IDs and the anchor
// a Shift range starts from. order is the list order of the IDs that can be
// selected (entries without an ID can't); nothing here changes its input.
export interface Selection {
  ids: ReadonlySet<string>;
  anchor: string;
}

/** The empty selection. */
export const none: Selection = { ids: new Set(), anchor: "" };

// select applies a click on clicked: plain selects only it, Ctrl toggles it, Shift
// selects the range from the anchor (Ctrl+Shift adds that range). Only a plain or
// Ctrl click moves the anchor, as in Explorer. A card not in order changes nothing.
export function select(sel: Selection, order: string[], clicked: string, { ctrl, shift }: { ctrl: boolean; shift: boolean }): Selection {
  const at = order.indexOf(clicked);
  if (at < 0) return sel;
  if (shift) {
    const from = order.indexOf(sel.anchor);
    if (from < 0) return { ids: new Set([...(ctrl ? sel.ids : []), clicked]), anchor: clicked }; // no anchor to range from
    const range = order.slice(Math.min(from, at), Math.max(from, at) + 1);
    return { ids: new Set([...(ctrl ? sel.ids : []), ...range]), anchor: sel.anchor };
  }
  if (ctrl) {
    const ids = new Set(sel.ids);
    if (!ids.delete(clicked)) ids.add(clicked);
    return { ids, anchor: clicked };
  }
  return { ids: new Set([clicked]), anchor: clicked };
}

// selectAll is Ctrl+A: every card, keeping the anchor if it is still in the list.
export function selectAll(sel: Selection, order: string[]): Selection {
  if (!order.length) return none;
  return { ids: new Set(order), anchor: order.includes(sel.anchor) ? sel.anchor : order[0] };
}

// prune drops the IDs and anchor that are no longer in order.
export function prune(sel: Selection, order: string[]): Selection {
  return { ids: new Set([...sel.ids].filter((id) => order.includes(id))), anchor: order.includes(sel.anchor) ? sel.anchor : "" };
}

// BulkPlan is what each bulk button will act on, in list order.
export interface BulkPlan {
  commit: FileView[];
  red: FileView[];
  empty: FileView[];
  discard: FileView[];
}

// bulkPlan sorts the selected views. Commit takes balanced files only: a red
// file's "Commit anyway" stays a one-file decision, so red ones are listed apart,
// and so are balanced ones with a statement the wallet already has every row of.
// Discard takes anything that isn't reading or committed, as the card's Discard does.
// An entry with no ID can't be selected, and one with no SHA can't be committed.
export function bulkPlan(views: FileView[], selected: ReadonlySet<string>): BulkPlan {
  const picked = views.filter((v) => v.ID && selected.has(v.ID));
  const balanced = picked.filter((v) => v.Status === "balanced" && v.SHA);
  const empty = (v: FileView) => v.Statements.some(allKnown);
  return {
    commit: balanced.filter((v) => !empty(v)),
    red: picked.filter((v) => v.Status === "red"),
    empty: balanced.filter(empty),
    discard: picked.filter((v) => v.Status !== "reading" && v.Status !== "committed"),
  };
}

// commitNow is the file with that ID as fresh, Go's newest list, has it, if a bulk
// commit still takes it: a commit before it in the batch can have stored its rows.
export const commitNow = (fresh: FileView[], id: string): FileView | undefined => bulkPlan(fresh, new Set([id])).commit[0];

// sameFile reports whether a and b are the same entry. A reload can give a listed
// file a new object, so the ID decides; a view without one is only itself.
export const sameFile = (a: Pick<FileView, "ID">, b: Pick<FileView, "ID">): boolean => a === b || (a.ID !== "" && a.ID === b.ID);

// bulkNote says what the bar's buttons leave out and why one is off; "" if nothing.
export function bulkNote(plan: BulkPlan): string {
  const notes = [];
  const red = plan.red.length;
  const empty = plan.empty.length;
  if (red) notes.push(`${count(red, "red file is", "red files are")} left out; commit ${red === 1 ? "it" : "them"} one at a time.`);
  if (empty) notes.push(`${count(empty, "file has", "files have")} a statement with no new rows and ${empty === 1 ? "is" : "are"} left out; commit ${empty === 1 ? "it" : "them"} one at a time.`);
  if (!red && !empty && !plan.commit.length) notes.push("None of these can be committed.");
  if (!plan.discard.length) notes.push("None of these can be discarded.");
  return notes.join(" ");
}

// bulkResult sums a batch up for one toast: how many succeeded, how many commitNow
// left out, then how many failed with the first error's own text.
export function bulkResult(verb: "Committed" | "Discarded", ok: number, errors: string[], left = 0): string {
  const done = ok > 0 || !errors.length ? `${verb} ${count(ok, "file", "files")}.` : "";
  const out = left ? `${left} ${left === 1 ? "was left out; its card says" : "were left out; their cards say"} why.` : "";
  const failed = errors.length ? `${errors.length} failed: ${errors[0]}` : "";
  return [done, out, failed].filter(Boolean).join(" ");
}

/** waitingStatements lists every statement in views that needs a new wallet, each with its file. */
export function waitingStatements(views: FileView[]): { view: FileView; s: StatementView }[] {
  return views.flatMap((view) => view.Statements.filter((s) => needsNewWallet(view, s)).map((s) => ({ view, s })));
}

// planKey names what the bulk bar shows: the selected count, the busy state and
// which files each list holds. The bar is rebuilt only when it changes, so a
// keyboard user's focus on its buttons survives the reloads that change nothing.
export const planKey = (plan: BulkPlan, selected: number, busy: boolean): string =>
  JSON.stringify([selected, busy, ...[plan.commit, plan.red, plan.empty, plan.discard].map((l) => l.map((v) => v.ID))]);

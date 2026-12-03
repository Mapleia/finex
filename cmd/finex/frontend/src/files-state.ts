// The files screen's logic, without the DOM.
import { count } from "./count.ts";
import type { FileView, StatementEdit, StatementView } from "./models.d.ts";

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
export function upsertFile(list: FileView[] | null, view: FileView): FileView[] {
  const out = [...(list ?? [])];
  let i = view.ID ? out.findIndex((v) => v.ID === view.ID) : -1;
  if (i < 0 && view.ID && view.SHA) i = out.findIndex((v) => v.SHA === view.SHA);
  if (i >= 0) out[i] = view;
  else out.push(view);
  return out;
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

export function statusText(status: string): string {
  return LABELS[status] ?? status;
}

// needsInput: the card shows an account select (several candidates, or none
// picked) or date fields.
export function needsInput(view: FileView): boolean {
  if (FIXED.includes(view.Status)) return false;
  return view.Statements.some((s) => s.Candidates.length > 1 || !s.AccountID || s.NeedsPeriod);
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
  const get = (name: string, have: string) => (values[name] ?? have ?? "").trim();
  return view.Statements.map((s) => ({
    Index: s.Index,
    AccountID: get(`account-${s.Index}`, s.AccountID),
    From: get(`from-${s.Index}`, s.From),
    To: get(`to-${s.Index}`, s.To),
  }));
}

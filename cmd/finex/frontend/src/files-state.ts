// The files screen's logic, without the DOM.
import type { FileView, StatementEdit } from "./models.d.ts";

const LABELS: Record<string, string> = {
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

// upsertFile returns list with view in place of the file with its SHA, or
// appended. A view without a SHA (one Go doesn't keep) is always appended.
export function upsertFile(list: FileView[] | null, view: FileView): FileView[] {
  const out = [...(list ?? [])];
  const i = view.SHA ? out.findIndex((v) => v.SHA === view.SHA) : -1;
  if (i >= 0) out[i] = view;
  else out.push(view);
  return out;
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

// resultChips labels the outcomes of a commit, in order, leaving out any that
// is zero.
export function resultChips(view: Pick<FileView, "New" | "AlreadyKnown" | "Categorized" | "Paired">): string[] {
  const all: [number, string][] = [
    [view.New, "new"],
    [view.AlreadyKnown, "already stored"],
    [view.Categorized, "categorized"],
    [view.Paired, "paired"],
  ];
  return all.filter(([n]) => n > 0).map(([n, label]) => `${n} ${label}`);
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

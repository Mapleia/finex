// Page logic for the wallets screen, kept free of the DOM so node --test can run it.
import { count } from "./count.ts";
import type { ExportView, MissingView, StatementBlock, TxnRow, WalletView } from "./models.d.ts";

/** A wallet's row state on the overview. */
export type WalletState = "red" | "uncategorized" | "nothing new" | "ready";

// blockersByStatement gives one entry per statement with its reasons in
// order, so a statement that is both a problem and a chain break shows once.
export function blockersByStatement(w: WalletView): { StatementID: number; Reasons: string[] }[] {
  const byID = new Map<number, { StatementID: number; Reasons: string[] }>();
  for (const b of w.Blockers ?? []) {
    if (!byID.has(b.StatementID)) byID.set(b.StatementID, { StatementID: b.StatementID, Reasons: [] });
    byID.get(b.StatementID)!.Reasons.push(b.Reason);
  }
  return [...byID.values()];
}

export function walletState(w: WalletView): WalletState {
  if ((w.Blockers ?? []).length > 0) return "red";
  if (w.Uncategorized > 0) return "uncategorized";
  if (w.Unexported === 0) return "nothing new";
  return "ready";
}

const STATE_LABELS: Record<WalletState, string> = {
  red: "Doesn't add up",
  ready: "Ready",
  uncategorized: "Uncategorized",
  "nothing new": "Nothing new",
};

// stateLabel is the plain label for a walletState value.
export const stateLabel = (state: WalletState): string => STATE_LABELS[state];

const STATUS_LABELS: Record<string, string> = {
  balanced: "Balanced",
  red: "Doesn't add up",
  accepted: "Accepted",
};

// statusLabel is the tag text for a StatementBlock.Status.
export const statusLabel = (status: string): string => STATUS_LABELS[status] ?? "Doesn't add up";

export const canExport = (w: WalletView): boolean => walletState(w) === "ready";

export const canAccept = (note?: string): boolean => (note ?? "").trim() !== "";

// exportSteps is what to do in Spendee with the built file, in order.
export function exportSteps(view: ExportView): string[] {
  const steps = [
    `In Spendee, import a file and upload "${view.Name}".`,
    `Pick the wallet "${view.Wallet}".`,
    `Leave "Include first row" unticked: it is the header.`,
    ...(view.Mapping ?? []),
  ];
  if (view.NewCategories.length > 0) {
    steps.push(`For the new categories, choose "Create a new Category".`);
  }
  steps.push(`Finish the import, then come back and click "I imported it into Spendee".`);
  return steps;
}

/** The wallet view's two checkboxes. */
export interface RowFilter {
  notInSpendee: boolean;
  uncategorized: boolean;
}

// filterRows keeps the rows every ticked filter accepts, in order. It hides
// rows only; the statement's figures stay as Go sent them.
export function filterRows(rows: TxnRow[], f: RowFilter): TxnRow[] {
  return rows.filter((r) => (!f.notInSpendee || r.Exported === "") && (!f.uncategorized || r.Category.trim() === ""));
}

// coverage is the earliest From to the latest To of the statements, or "".
export function coverage(sts: Pick<StatementBlock, "From" | "To">[]): string {
  if (sts.length === 0) return "";
  const from = sts.map((s) => s.From).reduce((a, b) => (b < a ? b : a));
  const to = sts.map((s) => s.To).reduce((a, b) => (b > a ? b : a));
  return `${from} to ${to}`;
}

// editLock is why a row's category and labels can't be edited here, or "" when
// they can. Go refuses the same rows.
export function editLock(r: Pick<TxnRow, "Exported" | "Held">): string {
  if (r.Exported) return "In Spendee";
  return r.Held ? "In a saved export" : "";
}

// missingLabel is the pill text for n missing periods, or "" for none.
export const missingLabel = (n: number): string => (n > 0 ? count(n, "missing", "missing") : "");

// missingState is a missing period's state column.
export const missingState = (m: Pick<MissingView, "Unavailable">): string => (m.Unavailable ? "Unavailable" : "Missing");

// Page logic for the wallets screen, kept free of the DOM so node --test can run it.
import type { BackfillView, ExportView, StatementBlock, TxnRow } from "./models.d.ts";

// hasBackfill is whether the wallet view's Backfill section has anything to
// show: a prompt, a mark, or missing periods.
export const hasBackfill = (b: BackfillView): boolean => b.Next !== "" || b.Marked !== "" || b.Missing.length > 0;

const STATUS_LABELS: Record<string, string> = {
  balanced: "Balanced",
  red: "Doesn't add up",
  accepted: "Accepted",
};

// statusLabel is the tag text for a StatementBlock.Status.
export const statusLabel = (status: string): string => STATUS_LABELS[status] ?? "Doesn't add up";

// exportSteps is what to do in the budgeting app with the built file, in order.
export function exportSteps(view: ExportView): string[] {
  const steps = [
    `In ${view.App}, import a file and upload "${view.Name}".`,
    `Pick the wallet "${view.Wallet}".`,
    `If ${view.App} offers "Include first row", leave it unticked: it is the header.`,
    ...view.Mapping,
  ];
  if (view.NewCategories.length > 0) {
    steps.push(`For the new categories, choose "Create a new Category".`);
  }
  steps.push(`Finish the import, then come back and click "${importText(view, "").confirm}".`);
  return steps;
}

/**
 * importText is the export panel's text that names the app: the confirm
 * button, the starting amount line, and the new-categories warning (only
 * when the app creates categories; "" otherwise).
 */
export function importText(v: Pick<ExportView, "App" | "Categories" | "StartingAmount" | "NewCategories">, currency: string) {
  const starting = startingAmountText(v.StartingAmount, currency);
  return {
    confirm: `I imported it into ${v.App}`,
    starting: starting && `${starting}. Set this as the starting balance in ${v.App} before you import.`,
    newCategories: v.Categories && v.NewCategories.length > 0
      ? `${v.App} will create these categories: ${v.NewCategories.join(", ")}. Check for typos.` : "",
  };
}

/** The wallet view's two checkboxes. */
export interface RowFilter {
  notExported: boolean;
  uncategorized: boolean;
}

// startingAmountText is the line naming the wallet's starting amount, or ""
// when the amount is unknown.
export function startingAmountText(amount: string, currency: string): string {
  return amount ? `Starting amount: ${amount} ${currency}` : "";
}

// filterRows keeps the rows every ticked filter accepts, in order. It hides
// rows only; the statement's figures stay as Go sent them.
export function filterRows(rows: TxnRow[], f: RowFilter): TxnRow[] {
  return rows.filter((r) => (!f.notExported || r.Exported === "") && (!f.uncategorized || r.Category.trim() === ""));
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
  if (r.Exported) return "Exported";
  return r.Held ? "In a saved export" : "";
}

/** The row Edit's category: blank means uncategorized; anything else must be listed. Go checks again. */
export function editCategory(typed: string, listed: string[]): { category: string } | { error: string } {
  const v = typed.trim();
  if (v && !listed.includes(v)) return { error: `'${v}' isn't one of your categories. Pick one from the list, or add it on Categorize first.` };
  return { category: v };
}

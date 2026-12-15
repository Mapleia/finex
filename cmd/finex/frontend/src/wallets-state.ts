// Page logic for the wallets screen, kept free of the DOM so node --test can run it.
import { count } from "./count.ts";
import type { BackfillView, ExportView, RemovedFile, StatementBlock, TxnRow, WalletBalance } from "./models.d.ts";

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
  return [
    `In ${view.App}, import a file and upload "${view.Name}".`,
    ...view.Steps,
    `Finish the import, then come back and click "${confirmText(view.App)}".`,
  ];
}

// confirmText is the label of the button that records the import.
const confirmText = (app: string): string => `I imported it into ${app}`;

/**
 * importText is the export panel's text that names the app: the confirm
 * button, the starting amount line, and the new-categories warning (only
 * when the app creates categories; "" otherwise).
 */
export function importText(v: Pick<ExportView, "App" | "Categories" | "StartingAmount" | "NewCategories">, currency: string) {
  const starting = startingAmountText(v.StartingAmount, currency);
  return {
    confirm: confirmText(v.App),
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

/** balanceText is the wallet view's balance line, or undefined when no balance is known. */
export function balanceText(b: WalletBalance, currency: string): { label: string; amount: string; detail: string; off: boolean } | undefined {
  if (!b.Amount) return undefined;
  const compared = b.OffBy ? `. The newest statement says ${b.Bank} ${currency}, off by ${b.OffBy} ${currency}`
    : b.Bank ? ", matches the newest statement" : "";
  return { label: b.Contributions ? "Net contributions" : "Balance", amount: `${b.Amount} ${currency}`, detail: `on ${b.Date}${compared}`, off: b.OffBy !== "" && !b.Accepted };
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

/** YearGroup is the statements that start in one year, and whether any is red. */
export interface YearGroup {
  year: string;
  blocks: StatementBlock[];
  red: boolean;
}

// groupByYear groups statements by the year of their From date, newest year
// first; each group keeps the input order.
export function groupByYear(blocks: StatementBlock[]): YearGroup[] {
  const groups = new Map<string, YearGroup>();
  for (const b of blocks) {
    const year = b.From.slice(0, 4);
    const g = groups.get(year) ?? { year, blocks: [], red: false };
    g.blocks.push(b);
    g.red ||= b.Status === "red";
    groups.set(year, g);
  }
  return [...groups.values()].sort((a, b) => (a.year < b.year ? 1 : -1));
}

// defaultYear is the year tab to open: the remembered one if it still exists,
// else the newest year with a red statement, else the newest. "" for no years.
export function defaultYear(groups: YearGroup[], remembered: string | undefined): string {
  return (groups.find((g) => g.year === remembered) ?? groups.find((g) => g.red) ?? groups[0])?.year ?? "";
}

// nextProblem is the red statement after the one with ID current, newest year
// first and in each year's order, wrapping round; the first when current is
// undefined or not red; undefined when none is red.
export function nextProblem(groups: YearGroup[], current: number | undefined): { year: string; id: number } | undefined {
  const red = groups.flatMap((g) => g.blocks.filter((b) => b.Status === "red").map((b) => ({ year: g.year, id: b.ID })));
  return red[(red.findIndex((p) => p.id === current) + 1) % red.length];
}

// fileCounts is "2 statements, 5 rows".
const fileCounts = (statements: number, rows: number): string =>
  `${count(statements, "statement", "statements")}, ${count(rows, "row", "rows")}`;

/** The Remove confirm for a band's file. The counts are that file's own: two copies can share a name and period. */
export const removeFileText = (b: Pick<StatementBlock, "File" | "FileStatements" | "FileRows">): string =>
  `Remove ${b.File}: ${fileCounts(b.FileStatements, b.FileRows)}. A backup is saved first. Categories you set by hand on these rows are lost; rules apply again when you import the file.`;

/** The toast after Remove, from what Go deleted. */
export const removedFile = (r: RemovedFile): string => `Removed ${r.Name}: ${fileCounts(r.Statements, r.Rows)}.`;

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

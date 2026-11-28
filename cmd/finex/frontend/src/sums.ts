// The arithmetic stack on a statement: Opening, In, Out, then a total.
// Go supplies every figure as text; the page does no money maths, it only
// picks which lines to show.
import type { StatementView } from "./models.d.ts";

/** The figures sumLines reads. A StatementDetail has no In or Out. */
export type Sums = Pick<StatementView, "Opening" | "Closing" | "RowsSum" | "OffBy">
  & Partial<Pick<StatementView, "In" | "InRows" | "Out" | "OutRows">>;

/** One line of the stack. */
export interface Line {
  kind: "line" | "muted" | "total" | "off";
  label: string;
  value: string;
}

const rows = (n: number | undefined) => `${n ?? 0} row${n === 1 ? "" : "s"}`;

// sumLines lists the lines for one statement, skipping empty values.
// Kinds: "line"; "muted" (a working line); "total" (a proven closing);
// "off" (the difference on a statement that doesn't add up). A closing is
// proven only when Go's row sum is present and equals it.
export function sumLines(s: Sums): Line[] {
  const out: Line[] = [];
  const add = (kind: Line["kind"], label: string, value: string | undefined) => { if (value) out.push({ kind, label, value }); };
  add("line", "Opening", s.Opening);
  add("line", `In, ${rows(s.InRows)}`, s.In);
  add("line", `Out, ${rows(s.OutRows)}`, s.Out);
  if (s.OffBy) {
    add("line", "Closing, from rows", s.RowsSum);
    add("muted", "Closing, as printed", s.Closing);
    add("off", "Off by", s.OffBy);
  } else if (s.RowsSum && s.RowsSum === s.Closing) {
    add("total", "Closing, as printed", s.Closing);
  } else {
    add("line", "Closing, from rows", s.RowsSum);
    add("line", "Closing, as printed", s.Closing);
  }
  return out;
}

// sumsTable draws the lines as a two-column table; Files and Wallets share it.
// Values go in via textContent.
export function sumsTable(lines: Line[]): HTMLTableElement {
  const table = document.createElement("table");
  table.className = "sums";
  const body = table.createTBody();
  for (const l of lines) {
    const row = body.insertRow();
    row.className = l.kind;
    row.insertCell().textContent = l.label;
    row.insertCell().textContent = l.value;
  }
  return table;
}

// The tables Settings draws for categories and labels: one usage table for both, and
// the read-only list of the rows behind one of them. Text only ever goes in via textContent.
import { el, headRow } from "./dom.ts";
import type { UsageRow, UsageView } from "./models.d.ts";

/** Kind is what a usage table lists, and the kind RowsWith takes. */
export type Kind = "category" | "label";

export interface UsageTableOptions {
  kind: Kind;
  items: UsageView[];
  /** onView runs when an item's View button is pressed; opener is that button. */
  onView(u: UsageView, opener: HTMLButtonElement): void;
  /** name is an item's name cell; default its text. */
  name?(u: UsageView): Node | string;
  /** actions are an item's buttons after View, and the rows to put under its row (a confirm row). */
  actions?(u: UsageView): { buttons: HTMLElement[]; rows?: HTMLElement[] };
  /** foot are rows that close the table (the add row). */
  foot?: HTMLElement[];
}

/** usageTable draws one row per item: its name, how many rows, rules and exported rows use it, and its buttons. */
export function usageTable(o: UsageTableOptions): HTMLTableElement {
  const rows = o.items.flatMap((u) => {
    const view = el("button", { type: "button", text: "View", "aria-label": `View rows with ${o.kind} ${u.Name}` });
    view.addEventListener("click", () => o.onView(u, view));
    const { buttons, rows: after = [] } = o.actions?.(u) ?? { buttons: [] };
    return [
      el("tr", {},
        el("td", {}, o.name?.(u) ?? u.Name),
        el("td", { className: "num", text: String(u.Rows) }),
        el("td", { className: "num", text: String(u.Rules) }),
        el("td", { className: "num", text: String(u.Exported) }),
        el("td", { className: "actions" }, view, ...buttons)),
      ...after,
    ];
  });
  return el("table", { className: "usage" },
    el("thead", {}, el("tr", {},
      el("th", { text: o.kind === "category" ? "Category" : "Label" }),
      el("th", { className: "num", text: "Rows" }), el("th", { className: "num", text: "Rules" }), el("th", { className: "num", text: "Exported" }),
      el("th", {}, el("span", { className: "sr-only", text: "Actions" })))),
    el("tbody", {}, ...rows, ...(o.foot ?? [])));
}

/** rowsTable lists rows read-only: the other of Category and Labels than the one it was asked by. */
export function rowsTable(kind: Kind, rows: UsageRow[]): HTMLTableElement {
  return el("table", { className: "usage" },
    headRow(["Date", "Wallet", "Description", "Amount", kind === "category" ? "Labels" : "Category", "Exported"]),
    el("tbody", {}, ...rows.map((r) => el("tr", {},
      el("td", { text: r.Date }), el("td", { text: r.Wallet }), el("td", { text: r.Description }),
      el("td", { className: "num", text: r.Amount }),
      el("td", { text: kind === "category" ? r.Labels.join(", ") : r.Category }),
      el("td", { text: r.Exported })))));
}

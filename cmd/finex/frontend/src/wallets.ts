// The wallets screen: one row per wallet, a statement detail with Accept, and
// the export panel. Text from Go goes in via textContent only.
import { errorText } from "./toast.ts";
import { blockersByStatement, walletState, stateLabel, canExport, canAccept, exportSteps } from "./wallets-state.ts";
import { sumLines, sumsTable } from "./sums.ts";
import type { GoApp } from "./api.ts";
import type { WalletView } from "./models.ts";

let App: GoApp, root: HTMLElement, list: HTMLTableElement, panel: HTMLDivElement, error: HTMLParagraphElement;

function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: Partial<HTMLElementTagNameMap[K]> = {}, ...kids: (Node | string)[]): HTMLElementTagNameMap[K] {
  const n = Object.assign(document.createElement(tag), props);
  n.append(...kids);
  return n;
}

function fail(err: unknown) {
  error.textContent = errorText(err);
}

async function call<T>(fn: () => Promise<T>): Promise<T | undefined> {
  error.textContent = "";
  try {
    return await fn();
  } catch (err) {
    fail(err);
    return undefined;
  }
}

// done runs a call that returns nothing; on success it closes the panel and reloads.
async function done(fn: () => Promise<void>) {
  error.textContent = "";
  try {
    await fn();
  } catch (err) {
    fail(err);
    return;
  }
  panel.replaceChildren();
  show();
}

export function mount(section: HTMLElement, app: GoApp) {
  App = app;
  root = section;
  error = el("p", { className: "wallets-error", role: "alert" });
  list = el("table", { className: "wallets-list" });
  panel = el("div", { className: "wallets-panel" });
  root.append(el("h1", { textContent: "Wallets" }), error, list, panel);
}

export async function show() {
  const ws = await call(() => App.Wallets());
  if (!ws) return;
  list.replaceChildren(el("thead", {}, el("tr", {},
    ...["Wallet", "Covers", "State", "Not exported", "Uncategorized", ""].map((t) => el("th", { textContent: t })))));
  const body = el("tbody");
  if (ws.length === 0) {
    body.append(el("tr", {}, el("td", { colSpan: 6, textContent: "No wallets yet. Add an account on the Setup screen." })));
  }
  for (const w of ws) body.append(...walletRows(w));
  list.append(body);
}

function walletRows(w: WalletView) {
  const state = walletState(w);
  const exportBtn = el("button", { type: "button", textContent: "Export", disabled: !canExport(w) });
  exportBtn.addEventListener("click", () => openExport(w));
  const covers = w.From ? `${w.From} to ${w.To} (${w.Statements})` : "No statements";
  const rows = [el("tr", {},
    el("td", { textContent: w.Wallet }),
    el("td", { textContent: covers }),
    el("td", {}, el("span", { className: `pill wallets-${state.replace(" ", "-")}`, textContent: stateLabel(state) })),
    el("td", { textContent: String(w.Unexported) }),
    el("td", { textContent: String(w.Uncategorized) }),
    el("td", {}, exportBtn))];
  for (const b of blockersByStatement(w)) {
    const link = el("button", { type: "button", className: "wallets-reason", textContent: b.Reasons.join("; ") });
    link.addEventListener("click", () => openDetail(w, b.StatementID));
    rows.push(el("tr", { className: "wallets-blocker" }, el("td", { colSpan: 6 }, link)));
  }
  return rows;
}

async function openDetail(w: WalletView, id: number) {
  const d = await call(() => App.StatementDetail(w.AccountID, id));
  if (!d) return;
  const rows = el("table", { className: "wallets-rows" },
    el("thead", {}, el("tr", {}, ...["Date", "Description", "Amount", "Category"].map((t) => el("th", { textContent: t, className: t === "Amount" ? "num" : "" })))),
    el("tbody", {}, ...(d.Rows ?? []).map((r) => el("tr", {},
      el("td", { textContent: r.Date }), el("td", { textContent: r.Description }),
      el("td", { className: "num", textContent: r.Amount }), el("td", { textContent: r.Category })))));
  const note = el("textarea", { rows: 2, placeholder: "Why this statement is right as it is" });
  const accept = el("button", { type: "button", className: "primary", textContent: "Accept", disabled: true });
  note.addEventListener("input", () => { accept.disabled = !canAccept(note.value); });
  accept.addEventListener("click", async () => {
    if (canAccept(note.value)) done(() => App.AcceptStatement(w.AccountID, id, note.value));
  });
  panel.replaceChildren(
    el("h2", { textContent: `${w.Wallet}: statement ${d.From} to ${d.To}` }),
    sumsTable(sumLines(d)),
    d.RowsSum ? "" : el("p", { className: "wallets-hint", textContent: "No printed opening to add the rows to." }),
    el("ul", { className: "wallets-problems" }, ...(d.Problems ?? []).map((p) => el("li", { textContent: p }))),
    el("p", { className: "wallets-hint", textContent: "Rows already stored under an earlier statement are shown with that one, so this row sum can differ from the problems printed above." }),
    rows,
    el("label", {}, "Note ", note),
    accept);
}

async function openExport(w: WalletView) {
  const v = await call(() => App.BuildExport(w.AccountID));
  if (!v) return;
  const save = el("button", { type: "button", className: "primary", textContent: "Save file…" });
  const confirm = el("button", { type: "button", className: "primary", textContent: "I imported it into Spendee", hidden: true });
  const kids: HTMLElement[] = [
    el("h2", { textContent: `Export ${v.Wallet}` }),
    el("p", { textContent: `${v.Name}: ${v.Rows} rows${v.Opening ? `, including an opening balance of ${v.Opening}` : ""}.` }),
    el("ol", { className: "wallets-steps" }, ...exportSteps(v).map((s) => el("li", { textContent: s }))),
  ];
  let ok: HTMLInputElement | undefined;
  if ((v.NewCategories ?? []).length > 0) {
    const tick = el("input", { type: "checkbox" });
    ok = tick;
    save.disabled = true;
    tick.addEventListener("change", () => { save.disabled = !tick.checked; });
    kids.push(
      el("p", { className: "wallets-warn", textContent: `Spendee will create these categories: ${(v.NewCategories ?? []).join(", ")}. Check for typos.` }),
      el("label", {}, tick, " These names are right"));
  }
  save.addEventListener("click", async () => {
    const saved = await call(() => App.SaveExport(v.AccountID, ok ? ok.checked : false));
    if (saved) confirm.hidden = false;
  });
  confirm.addEventListener("click", () => done(() => App.ConfirmExport(v.AccountID)));
  kids.push(el("div", { className: "wallets-actions" }, save, confirm));
  panel.replaceChildren(...kids);
}

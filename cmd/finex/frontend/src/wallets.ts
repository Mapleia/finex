// The wallets screen: one row per wallet, a wallet view with every statement,
// a statement detail with Accept, and the export panel. Text from Go goes in via textContent only.
import { errorText } from "./toast.ts";
import { blockersByStatement, walletState, stateLabel, canExport, canAccept, exportSteps, filterRows, coverage, statusLabel } from "./wallets-state.ts";
import type { RowFilter, WalletState } from "./wallets-state.ts";
import { sumLines, sumsTable } from "./sums.ts";
import type { GoApp } from "./api.d.ts";
import type { StatementBlock, WalletDetailView, WalletView } from "./models.d.ts";

let App: GoApp, root: HTMLElement, title: HTMLHeadingElement, list: HTMLTableElement, panel: HTMLDivElement, view: HTMLDivElement, error: HTMLParagraphElement;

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
  title = el("h1", { textContent: "Wallets" });
  view = el("div", { className: "wallet-view", hidden: true });
  root.append(title, error, list, panel, view);
  root.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !view.hidden) closeView();
  });
}

// setView swaps the wallet list (with its panel) for the wallet view, or back.
function setView(open: boolean) {
  title.hidden = list.hidden = panel.hidden = open;
  view.hidden = !open;
}

export async function show() {
  setView(false);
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
  const nameBtn = el("button", { type: "button", className: "wallets-name", textContent: w.Wallet });
  nameBtn.dataset.account = w.AccountID;
  nameBtn.addEventListener("click", () => openWallet(w));
  const covers = w.From ? `${w.From} to ${w.To} (${w.Statements})` : "No statements";
  const rows = [el("tr", {},
    el("td", {}, nameBtn),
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
    el("tbody", {}, ...d.Rows.map((r) => el("tr", {},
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
    el("ul", { className: "wallets-problems" }, ...d.Problems.map((p) => el("li", { textContent: p }))),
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
  if (v.NewCategories.length > 0) {
    const tick = el("input", { type: "checkbox" });
    ok = tick;
    save.disabled = true;
    tick.addEventListener("change", () => { save.disabled = !tick.checked; });
    kids.push(
      el("p", { className: "wallets-warn", textContent: `Spendee will create these categories: ${v.NewCategories.join(", ")}. Check for typos.` }),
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

// closeView returns to the list and puts focus back on the wallet's button.
async function closeView() {
  const id = view.dataset.account ?? "";
  await show();
  list.querySelector<HTMLButtonElement>(`button.wallets-name[data-account="${CSS.escape(id)}"]`)?.focus();
}

async function openWallet(w: WalletView) {
  const d = await call(() => App.WalletDetail(w.AccountID));
  if (!d) return;
  view.dataset.account = d.AccountID;
  const filter: RowFilter = { notInSpendee: false, uncategorized: false };
  const blocks = el("div", { className: "wallet-blocks" });
  const draw = () => blocks.replaceChildren(...(d.Statements.length === 0
    ? [el("p", { className: "wallets-hint", textContent: "No statements yet." })]
    : d.Statements.map((b) => blockView(b, filter))));
  const tick = (key: keyof RowFilter, text: string) => {
    const box = el("input", { type: "checkbox" });
    box.addEventListener("change", () => { filter[key] = box.checked; draw(); });
    return el("label", {}, box, text);
  };
  const back = el("button", { type: "button", className: "wallet-back", textContent: "← Wallets" });
  back.addEventListener("click", closeView);
  const heading = el("h1", { textContent: d.Wallet, tabIndex: -1 });
  const filters = el("div", { className: "wallet-filters" },
    tick("notInSpendee", "Only not in Spendee"), tick("uncategorized", "Only uncategorized"));
  filters.setAttribute("role", "group");
  filters.setAttribute("aria-label", "Filters");
  const state = d.State as WalletState;
  const span = coverage(d.Statements);
  view.replaceChildren(back,
    el("header", { className: "wallet-head" }, heading,
      el("span", { className: `pill wallets-${state.replace(" ", "-")}`, textContent: stateLabel(state) }),
      el("p", { className: "wallet-sub", textContent: span ? `${d.Currency} · ${span}` : d.Currency })),
    filters, blocks);
  draw();
  setView(true);
  heading.focus();
}

// blockView draws one statement: its header and tag, the rows the filter
// keeps, and the arithmetic stack.
function blockView(b: StatementBlock, filter: RowFilter): HTMLElement {
  const rows = filterRows(b.Rows, filter);
  const none = (text: string) => el("p", { className: "wallets-hint", textContent: text });
  let table: HTMLElement;
  if (rows.length > 0) {
    table = el("table", { className: "wallet-rows" },
      el("thead", {}, el("tr", {}, ...["Date", "Description", "Amount", "Category · Labels", "Spendee"].map((t) => el("th", { textContent: t, className: t === "Amount" ? "num" : "" })))),
      el("tbody", {}, ...rows.map((r) => el("tr", {},
        el("td", { className: "wallet-date", textContent: r.Date }),
        el("td", { textContent: r.Description }),
        el("td", { className: "num", textContent: r.Amount }),
        el("td", {}, r.Category ? el("span", { textContent: [r.Category, ...(r.Labels ?? [])].join(" · ") }) : el("span", { className: "wallet-none", textContent: "Uncategorized" })),
        el("td", { className: r.Exported ? "wallet-date" : "wallet-not-yet", textContent: r.Exported || "Not yet" })))));
    table.setAttribute("aria-label", `Rows from ${b.From} to ${b.To}`);
  } else {
    table = none(b.Rows.length > 0 ? "No rows match the filters." : "No rows in this statement.");
  }
  const tag = el("span", { className: "pill", textContent: statusLabel(b.Status) });
  tag.dataset.status = b.Status;
  return el("section", { className: "wallet-block" },
    el("header", {}, el("h2", {}, `${b.From} to ${b.To}`, el("span", { className: "wallet-file", textContent: ` · ${b.File}` })), tag),
    table, sumsTable(sumLines(b)),
    ...(b.Status === "accepted" && b.AcceptNote ? [el("p", { className: "wallet-note", textContent: b.AcceptNote })] : []));
}

// The wallets screen: one row per wallet, a wallet view with every statement,
// a statement detail with Accept, and the export panel. Text from Go goes in via textContent only.
import { el } from "./dom.ts";
import { errorText, toastError } from "./toast.ts";
import { chipField, pickField } from "./chips.ts";
import { categoryOptions } from "./categorize-state.ts";
import { recent, remember } from "./recent.ts";
import { hasBackfill, walletState, stateLabel, canExport, canAccept, exportSteps, filterRows, coverage, statusLabel, editLock, missingLabel, editCategory } from "./wallets-state.ts";
import type { RowFilter, WalletState } from "./wallets-state.ts";
import { sumLines, sumsTable } from "./sums.ts";
import type { GoApp } from "./api.d.ts";
import type { BackfillView, StatementBlock, TxnRow, WalletDetailView, WalletView } from "./models.d.ts";

let App: GoApp, root: HTMLElement, title: HTMLHeadingElement, list: HTMLTableElement, panel: HTMLDivElement, view: HTMLDivElement, error: HTMLParagraphElement;

// statePill is the coloured tag for a wallet's state.
function statePill(state: WalletState) {
  return el("span", { className: `pill wallets-${state.replace(" ", "-")}`, text: stateLabel(state) });
}

// headRow is a table head with one th per column; Amount is right-aligned.
function headRow(cols: string[]) {
  return el("thead", {}, el("tr", {}, ...cols.map((t) => el("th", { text: t, className: t === "Amount" ? "num" : "" }))));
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

// done runs a write; on success it closes the panel and reloads.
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
  title = el("h1", { text: "Wallets" });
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
  if (ws.length === 0) {
    // One muted line, never a bare header.
    list.replaceChildren(el("tbody", {}, el("tr", {}, el("td", { colSpan: 6, className: "wallets-hint", text: "No wallets yet. Add an account on the Setup screen." }))));
    return;
  }
  list.replaceChildren(el("thead", {}, el("tr", {},
    ...["Wallet", "Covers", "State", "Not exported", "Uncategorized", ""].map((t) => el("th", { text: t })))));
  const body = el("tbody");
  for (const w of ws) body.append(...walletRows(w));
  list.append(body);
}

function walletRows(w: WalletView) {
  const state = walletState(w);
  const exportBtn = el("button", { type: "button", text: "Export", disabled: !canExport(w) });
  exportBtn.addEventListener("click", () => openExport(w));
  const nameBtn = el("button", { type: "button", className: "wallets-name", text: w.Wallet });
  nameBtn.dataset.account = w.AccountID;
  nameBtn.addEventListener("click", () => openWallet(w));
  const covers = w.From ? `${w.From} to ${w.To} (${w.Statements})` : "No statements";
  const rows = [el("tr", {},
    el("td", {}, nameBtn, ...nextLine(w)),
    el("td", { text: covers }),
    el("td", {}, statePill(state)),
    el("td", { text: String(w.Unexported) }),
    el("td", { text: String(w.Uncategorized) }),
    el("td", {}, exportBtn))];
  for (const b of w.Blockers) {
    const link = el("button", { type: "button", className: "wallets-reason", text: b.Period });
    link.addEventListener("click", () => openDetail(w, b.StatementID));
    rows.push(el("tr", { className: "wallets-blocker" }, el("td", { colSpan: 6 }, link)));
  }
  return rows;
}

// nextLine is the muted backfill line under a wallet's name, with its missing-count pill.
function nextLine(w: WalletView): HTMLElement[] {
  const pill = missingLabel(w.Missing);
  if (!w.Next && !pill) return [];
  return [el("div", { className: "wallets-next" }, w.Next, ...(pill ? [" ", el("span", { className: "pill wallets-missing", text: pill })] : []))];
}

async function openDetail(w: WalletView, id: number) {
  const d = await call(() => App.StatementDetail(w.AccountID, id));
  if (!d) return;
  const rows = el("table", { className: "wallets-rows" },
    headRow(["Date", "Description", "Amount", "Category"]),
    el("tbody", {}, ...d.Rows.map((r) => el("tr", {},
      el("td", { text: r.Date }), el("td", { text: r.Description }),
      el("td", { className: "num", text: r.Amount }), el("td", { text: r.Category })))));
  const note = el("textarea", { rows: 2, placeholder: "Why this statement is right as it is" });
  const accept = el("button", { type: "button", className: "primary", text: "Accept", disabled: true });
  note.addEventListener("input", () => { accept.disabled = !canAccept(note.value); });
  accept.addEventListener("click", async () => {
    if (canAccept(note.value)) done(() => App.AcceptStatement(w.AccountID, id, note.value));
  });
  panel.replaceChildren(
    el("h2", { text: `${w.Wallet}: statement ${d.From} to ${d.To}` }),
    el("ul", { className: "wallets-problems" }, ...d.Blockers.map((r) => el("li", { text: r }))),
    sumsTable(sumLines(d)),
    d.RowsSum ? "" : el("p", { className: "wallets-hint", text: "No printed opening to add the rows to." }),
    el("ul", { className: "wallets-problems" }, ...d.Problems.map((p) => el("li", { text: p }))),
    el("p", { className: "wallets-hint", text: "Rows already stored under an earlier statement are shown with that one, so this row sum can differ from the problems printed above." }),
    rows,
    el("label", {}, "Note ", note),
    accept);
}

async function openExport(w: WalletView) {
  const v = await call(() => App.BuildExport(w.AccountID));
  if (!v) return;
  const save = el("button", { type: "button", className: "primary", text: "Save file…" });
  const confirm = el("button", { type: "button", className: "primary", text: "I imported it into Spendee", hidden: true });
  const kids: HTMLElement[] = [
    el("h2", { text: `Export ${v.Wallet}` }),
    el("p", { text: `${v.Name}: ${v.Rows} rows${v.Opening ? `, including an opening balance of ${v.Opening}` : ""}.` }),
    el("ol", { className: "wallets-steps" }, ...exportSteps(v).map((s) => el("li", { text: s }))),
  ];
  let ok: HTMLInputElement | undefined;
  if (v.NewCategories.length > 0) {
    const tick = el("input", { type: "checkbox" });
    ok = tick;
    save.disabled = true;
    tick.addEventListener("change", () => { save.disabled = !tick.checked; });
    kids.push(
      el("p", { className: "wallets-warn", text: `Spendee will create these categories: ${v.NewCategories.join(", ")}. Check for typos.` }),
      el("label", {}, tick, " These names are right"));
  }
  save.addEventListener("click", async () => {
    const res = await call(() => App.SaveExport(v.AccountID, ok ? ok.checked : false));
    if (res?.Saved) confirm.hidden = false;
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
  const first = await call(() => App.WalletDetail(w.AccountID));
  if (!first) return;
  let d: WalletDetailView = first;
  view.dataset.account = d.AccountID;
  const filter: RowFilter = { notInSpendee: false, uncategorized: false };
  const blocks = el("div", { className: "wallet-blocks" });
  const guide = el("section", { className: "wallet-backfill" });
  let askedNo = false; // "No, keep going back" only hides the question
  const drawGuide = () => {
    guide.replaceChildren(...backfillSection(w.AccountID, d.Backfill, askedNo, () => { askedNo = true; drawGuide(); },
      () => reload(() => guide.querySelector("h2"))));
    guide.hidden = !hasBackfill(d.Backfill);
  };
  const drawBlocks = () => blocks.replaceChildren(...(d.Statements.length === 0
    ? [el("p", { className: "wallets-hint", text: "No statements yet." })]
    : d.Statements.map((b) => blockView(b, filter, (r, cell) => editRow(r, cell,
      () => reload(() => blocks.querySelector(`button.wallet-edit[data-row="${r.ID}"]`)))))));
  // reload fetches the wallet again after an edit, keeping the filters, then
  // focuses what target finds, or the heading when it is gone.
  const reload = async (target: () => HTMLElement | null) => {
    const next = await call(() => App.WalletDetail(w.AccountID));
    if (!next) return;
    d = next;
    pill.replaceWith(pill = statePill(d.State as WalletState));
    drawGuide();
    drawBlocks();
    (target() ?? heading).focus();
  };
  const tick = (key: keyof RowFilter, text: string) => {
    const box = el("input", { type: "checkbox" });
    box.addEventListener("change", () => { filter[key] = box.checked; drawBlocks(); });
    return el("label", {}, box, text);
  };
  const back = el("button", { type: "button", className: "wallet-back", text: "← Wallets" });
  back.addEventListener("click", closeView);
  const heading = el("h1", { text: d.Wallet, tabIndex: -1 });
  const filters = el("div", { className: "wallet-filters" },
    tick("notInSpendee", "Only not in Spendee"), tick("uncategorized", "Only uncategorized"));
  filters.setAttribute("role", "group");
  filters.setAttribute("aria-label", "Filters");
  let pill = statePill(d.State as WalletState);
  const span = coverage(d.Statements);
  view.replaceChildren(back,
    el("header", { className: "wallet-head" }, heading,
      pill,
      el("p", { className: "wallet-sub", text: span ? `${d.Currency} · ${span}` : d.Currency })),
    guide, filters, blocks);
  drawGuide();
  drawBlocks();
  setView(true);
  heading.focus();
}

// backfillSection is the Backfill section: the prompt or mark, its offers
// and the missing periods. Each write reloads the wallet; a refusal is a toast.
function backfillSection(accountID: string, b: BackfillView, askedNo: boolean, dismiss: () => void, reload: () => Promise<void>): HTMLElement[] {
  const write = async (fn: () => Promise<void>) => {
    try {
      await fn();
    } catch (err) {
      toastError(err);
    }
    await reload();
  };
  const button = (text: string, onclick: () => void, label?: string) =>
    el("button", { type: "button", text, onclick, ...(label ? { "aria-label": label } : {}) });
  const out: HTMLElement[] = [el("h2", { text: "Backfill", tabIndex: -1 })];
  for (const text of [b.Next, b.Marked]) if (text) out.push(el("p", { className: "wallet-next", text }));
  if (b.OfferFirst && !askedNo) {
    out.push(el("p", { text: "Opening balance is $0.00. Is this the first statement since the account opened?" }),
      el("div", { className: "wallets-actions" },
        button("Yes, this is the start", () => write(() => App.MarkFirstStatement(accountID, b.StatementID))),
        button("No, keep going back", dismiss)));
  }
  const offers: HTMLElement[] = [];
  if (b.OfferNoOlder) offers.push(button("The bank has nothing older", () => write(() => App.MarkNothingOlder(accountID, b.StatementID))));
  if (b.CanResume) offers.push(button("Keep going back", () => write(() => App.ResumeBackfill(accountID))));
  if (offers.length > 0) out.push(el("div", { className: "wallets-actions" }, ...offers));
  if (b.Missing.length > 0) {
    out.push(el("table", { className: "wallet-gaps" },
      headRow(["From", "To", "State", ""]),
      el("tbody", {}, ...b.Missing.map((m) => {
        const action = !m.Markable ? "Runs to today" : m.Unavailable
          ? button("Undo", () => write(() => App.UnmarkUnavailable(accountID, m.From, m.To)), `Undo: ${m.From} to ${m.To}`)
          : button("Mark unavailable", () => write(() => App.MarkUnavailable(accountID, m.From, m.To)), `Mark unavailable: ${m.From} to ${m.To}`);
        return el("tr", {},
          el("td", { className: "wallet-date", text: m.From }), el("td", { className: "wallet-date", text: m.To }),
          el("td", { text: m.Unavailable ? "Unavailable" : "Missing" }), el("td", {}, action));
      }))));
  }
  return out;
}

// blockView draws one statement: its header and tag, the rows the filter
// keeps, and the arithmetic stack.
function blockView(b: StatementBlock, filter: RowFilter, edit: (r: TxnRow, cell: HTMLElement) => void): HTMLElement {
  const rows = filterRows(b.Rows, filter);
  const none = (text: string) => el("p", { className: "wallets-hint", text: text });
  let table: HTMLElement;
  if (rows.length > 0) {
    table = el("table", { className: "wallet-rows" },
      headRow(["Date", "Description", "Category · Labels", "Spendee", "Amount", ""]),
      el("tbody", {}, ...rows.map((r) => {
        const cell = el("td", {}, categoryText(r));
        const lock = editLock(r);
        let action: HTMLElement = el("span", { className: "wallet-not-yet", text: lock });
        if (!lock) {
          action = el("button", { type: "button", className: "wallet-edit", text: "Edit", "aria-label": `Edit ${r.Date} ${r.Description}` });
          action.dataset.row = String(r.ID);
          action.addEventListener("click", () => edit(r, cell));
        }
        return el("tr", {},
          el("td", { className: "wallet-date", text: r.Date }),
          el("td", { text: r.Description }),
          cell,
          el("td", { className: r.Exported ? "wallet-date" : "wallet-not-yet", text: r.Exported || "Not yet" }),
          el("td", { className: "num", text: r.Amount }),
          el("td", {}, action));
      })));
    table.setAttribute("aria-label", `Rows from ${b.From} to ${b.To}`);
  } else {
    table = none(b.Rows.length > 0 ? "No rows match the filters." : "No rows in this statement.");
  }
  const tag = el("span", { className: "pill", text: statusLabel(b.Status) });
  tag.dataset.status = b.Status;
  return el("section", { className: "wallet-block" },
    el("header", {}, el("h2", {}, `${b.From} to ${b.To}`, el("span", { className: "wallet-file", text: ` · ${b.File}` })), tag),
    table, sumsTable(sumLines(b)),
    ...(b.Status === "accepted" && b.AcceptNote ? [el("p", { className: "wallet-note", text: b.AcceptNote })] : []));
}

// categoryText is a row's category and labels, or "Uncategorized".
function categoryText(r: TxnRow): HTMLElement {
  return r.Category ? el("span", { text: [r.Category, ...(r.Labels ?? [])].join(" · ") }) : el("span", { className: "wallet-none", text: "Uncategorized" });
}

// editRow swaps a row's category cell for a form: a category select and the
// label chips. Save sends the row's whole new state to Go, then reloads.
async function editRow(r: TxnRow, cell: HTMLElement, reload: () => Promise<void>) {
  let categories: string[], labels: string[];
  try {
    [categories, labels] = await Promise.all([App.Categories(), App.Labels()]);
  } catch (err) {
    toastError(err);
    return;
  }
  // A category no longer in the list stays pickable, so Save keeps it.
  const listed = r.Category && !categories.includes(r.Category) ? [...categories, r.Category] : categories;
  const pick = pickField({ id: `wallet-cat-${r.ID}`, rank: (text) => categoryOptions(text, listed, recent("category")), onChange: () => {} });
  pick.input.value = r.Category;
  pick.input.placeholder = "Uncategorized";
  pick.input.setAttribute("aria-label", "Category");
  const chips = chipField({ id: `wallet-edit-${r.ID}`, known: () => labels, onChange: () => {} });
  chips.set(r.Labels ?? []);
  const save = el("button", { type: "button", text: "Save" });
  const cancel = el("button", { type: "button", text: "Cancel" });
  cancel.addEventListener("click", () => cell.replaceChildren(categoryText(r)));
  save.addEventListener("click", async () => {
    try {
      const c = editCategory(pick.input.value, listed);
      if ("error" in c) {
        pick.input.focus();
        toastError(c.error);
        return;
      }
      const picked = chips.withTyped();
      await App.EditRow({ ID: r.ID, Category: c.category, Labels: picked });
      remember("category", [c.category]);
      remember("labels", picked);
    } catch (err) {
      toastError(err);
    }
    await reload();
  });
  cell.replaceChildren(el("div", { className: "wallet-edit-form" }, pick.root, chips.root, el("div", {}, save, cancel)));
  pick.input.focus();
}

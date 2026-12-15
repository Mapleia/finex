// The wallets screen: one row per wallet with Add wallet and the statements
// waiting for an account, a wallet view with every statement and its Edit and
// Remove, a statement detail with Accept, and the export panel. Text from Go
// goes in via textContent only.
import { el, headRow } from "./dom.ts";
import { tip } from "./tips.ts";
import { accountForm, removeButton } from "./accounts.ts";
import { confirmDialog } from "./confirm.ts";
import { blankForm, formFromAccount } from "./accounts-state.ts";
import { upsertFile } from "./files-state.ts";
import { paintWaiting, type NewWallet } from "./waiting.ts";
import { errorText, toast, toastError, whileDisabled } from "./toast.ts";
import { chipField, pickField } from "./chips.ts";
import { suggest } from "./categorize-state.ts";
import { recent, remember } from "./recent.ts";
import { balanceText, hasBackfill, exportSteps, importText, startingAmountText, filterRows, coverage, statusLabel, editLock, editCategory, groupByYear, defaultYear, nextProblem, removeFileText, removedFile } from "./wallets-state.ts";
import { lastTab, sideTabs } from "./side-tabs.ts";
import type { RowFilter } from "./wallets-state.ts";
import { sumLines, sumsTable } from "./sums.ts";
import type { GoApp, On } from "./api.d.ts";
import type { AccountForm, AccountView, BackfillView, FileView, SetupOptions, StatementBlock, TxnRow, WalletDetailView, WalletView } from "./models.d.ts";

let App: GoApp, root: HTMLElement, title: HTMLHeadingElement, list: HTMLTableElement, panel: HTMLDivElement, view: HTMLDivElement, error: HTMLParagraphElement;
let above: HTMLDivElement, addButton: HTMLButtonElement, sheetButton: HTMLButtonElement, formSlot: HTMLDivElement, waitingBox: HTMLElement; // the list screen above the table
let options: Promise<SetupOptions>;
let files: FileView[] = [];
let newWallet: NewWallet;
let draft: AccountForm | undefined; // editDraft ran: the next show opens the form filled with it

const STATE_LABELS: Record<string, string> = {
  red: "Doesn't add up",
  incomplete: "Missing statements",
  ready: "Ready",
  uncategorized: "Uncategorized",
  "nothing new": "Nothing new",
};

// statePill is the coloured tag for a wallet's state, as Go sets it.
function statePill(state: string) {
  return el("span", { className: `pill wallets-${state.replace(" ", "-")}`, text: STATE_LABELS[state] });
}

function fail(err: unknown) {
  error.textContent = errorText(err);
}

async function call<T>(fn: () => Promise<T>, clear = true): Promise<T | undefined> {
  if (clear) error.textContent = "";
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

export function mount(section: HTMLElement, app: GoApp, on: On, onNewWallet: NewWallet) {
  App = app;
  root = section;
  newWallet = onNewWallet;
  options = app.SetupOptions();
  on("file:prepared", (v) => {
    files = upsertFile(files, v);
    paintWaiting(waitingBox, files, newWallet);
  });
  on("folder:looked", (look) => {
    // The folder committed statements. An open wallet reloads when closed; a form, a panel or a focused button isn't disturbed.
    if (look.Committed > 0 && view.hidden && !formSlot.hasChildNodes() && !panel.hasChildNodes() && !list.contains(document.activeElement)) show(true);
  });
  addButton = el("button", { type: "button", className: "primary", text: "Add wallet", onclick: () => openForm(formSlot, blankForm(), undefined, addButton, show) });
  formSlot = el("div", { className: "wallets-form" });
  waitingBox = el("section", { className: "waiting-list", "aria-labelledby": "waiting-title", hidden: true });
  sheetButton = el("button", { type: "button", text: "Export all for a spreadsheet", onclick: saveSheet });
  above = el("div", { className: "wallets-top" }, addButton, sheetButton, formSlot, waitingBox);
  error = el("p", { className: "wallets-error", role: "alert" });
  list = el("table", { className: "wallets-list" });
  panel = el("div", { className: "wallets-panel" });
  title = el("h1", { text: "Wallets" });
  view = el("div", { className: "wallet-view", hidden: true });
  root.append(title, error, above, list, panel, view);
  root.addEventListener("keydown", (e) => {
    // Escape in a form, confirm or dialog closes only that.
    if (e.key === "Escape" && !view.hidden && !(e.target as Element).closest(".account-form, .confirm-box, dialog")) closeView();
  });
}

// saveSheet asks Go to save every row as a spreadsheet file; false is a cancelled dialog.
async function saveSheet() {
  sheetButton.disabled = true;
  try {
    if (await App.SaveSheet()) toast("Saved.");
  } catch (err) {
    toastError(err);
  } finally {
    sheetButton.disabled = false;
  }
}

// editDraft loads f as a new wallet in the form. The next show opens the form
// above the list, so the draft from a Files card is never lost.
export function editDraft(f: AccountForm) {
  draft = f;
}

// openForm fills slot with the account form for form. Cancel and a save close it
// and focus opener; a save also runs onSaved.
async function openForm(slot: HTMLElement, form: AccountForm, current: AccountView | undefined, opener: HTMLElement, onSaved: () => void) {
  let opts: SetupOptions;
  try {
    opts = await options;
  } catch (err) {
    toastError(err);
    return;
  }
  const close = () => {
    slot.replaceChildren();
    opener.focus();
  };
  slot.replaceChildren(accountForm({ app: App, options: opts, draft: form, current, onSaved: () => { close(); onSaved(); }, onCancel: close }));
  slot.querySelector("input")?.focus();
}

// setView swaps the wallet list (with its panel) for the wallet view, or back.
function setView(open: boolean) {
  title.hidden = above.hidden = list.hidden = panel.hidden = open;
  view.hidden = !open;
}

// show reads the list again; background is a reload nobody asked for, which leaves the error line alone.
export async function show(background = false) {
  setView(false);
  if (draft) {
    const d = draft;
    draft = undefined;
    await openForm(formSlot, d, undefined, addButton, show);
  }
  const loaded = await call(() => Promise.all([App.Wallets(), App.PendingFiles()]), !background);
  if (!loaded) return;
  const [ws] = loaded;
  files = loaded[1];
  paintWaiting(waitingBox, files, newWallet);
  if (ws.length === 0) {
    // One muted line, never a bare header.
    list.replaceChildren(el("tbody", {}, el("tr", {}, el("td", { colSpan: 7, className: "hint", text: "No wallets yet." }))));
    return;
  }
  list.replaceChildren(headRow(["Wallet", "Covers", "Statements", "State", "Not exported", "Uncategorized", ""]));
  const body = el("tbody");
  for (const w of ws) body.append(...walletRows(w));
  list.append(body);
}

function walletRows(w: WalletView) {
  const exportBtn = el("button", { type: "button", text: "Export", disabled: w.State !== "ready" });
  exportBtn.addEventListener("click", () => openExport(w));
  const editBtn = el("button", { type: "button", text: "Edit" });
  editBtn.setAttribute("aria-label", `Edit wallet ${w.Wallet}`);
  editBtn.addEventListener("click", async () => {
    const account = (await call(() => App.Accounts()))?.find((a) => a.ID === w.AccountID);
    if (account) await openForm(formSlot, formFromAccount(account), account, editBtn, show);
  });
  const nameBtn = el("button", { type: "button", className: "link-button wallets-name", text: w.Wallet });
  nameBtn.dataset.account = w.AccountID;
  nameBtn.addEventListener("click", () => openWallet(w.AccountID));
  const covers = w.From ? `${w.From} to ${w.To}` : "No statements";
  const rows = [el("tr", {},
    el("td", {}, nameBtn, ...nextLine(w)),
    el("td", { text: covers }),
    el("td", { text: String(w.Statements) }),
    el("td", {}, statePill(w.State), ...missingPill(w)),
    el("td", { text: String(w.Unexported) }),
    el("td", { text: String(w.Uncategorized) }),
    el("td", { className: "wallets-row-actions" }, editBtn, exportBtn))];
  for (const b of w.Blockers) {
    const link = el("button", { type: "button", className: "link-button wallets-reason", text: b.Period });
    link.addEventListener("click", () => openDetail(w, b.StatementID));
    rows.push(el("tr", { className: "wallets-blocker" }, el("td", { colSpan: 7 }, link)));
  }
  return rows;
}

// nextLine is the muted backfill line under a wallet's name, with its missing-count pill.
function nextLine(w: WalletView): HTMLElement[] {
  return w.Next ? [el("div", { className: "wallets-next hint small", text: w.Next })] : [];
}

// missingPill is the "N missing" pill shown beside the state, or nothing.
function missingPill(w: WalletView): (string | HTMLElement)[] {
  return w.Missing > 0 ? [" ", el("span", { className: "pill wallets-missing", text: `${w.Missing} missing` })] : [];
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
  note.addEventListener("input", () => { accept.disabled = note.value.trim() === ""; });
  accept.addEventListener("click", () => done(() => App.AcceptStatement(w.AccountID, id, note.value)));
  panel.replaceChildren(
    el("h2", { text: `${w.Wallet}: statement ${d.From} to ${d.To}` }),
    el("ul", { className: "wallets-problems" }, ...d.Blockers.map((r) => el("li", { text: r }))),
    sumsTable(sumLines(d)),
    d.RowsSum ? "" : el("p", { className: "hint", text: "No printed opening to add the rows to." }),
    el("ul", { className: "wallets-problems" }, ...d.Problems.map((p) => el("li", { text: p }))),
    tip("wallets-row-sum", "Row sum", "Rows already stored under an earlier statement are shown with that one, so this row sum can differ from the problems printed above."),
    rows,
    el("label", {}, "Note ", note),
    accept);
}

async function openExport(w: WalletView) {
  const v = await call(() => App.BuildExport(w.AccountID));
  if (!v) return;
  const save = el("button", { type: "button", className: "primary", text: "Save file…" });
  const text = importText(v, w.Currency);
  const confirm = el("button", { type: "button", className: "primary", text: text.confirm, hidden: true });
  const kids: HTMLElement[] = [
    el("h2", { text: `Export ${v.Wallet}` }),
    el("p", { text: `${v.Name}: ${v.Rows} rows.` }),
    ...(text.starting ? [el("p", { text: text.starting })] : []),
    el("ol", { className: "wallets-steps" }, ...exportSteps(v).map((s) => el("li", { text: s }))),
  ];
  const ok = el("input", { type: "checkbox" }); // only shown, so only ticked, when there are new categories
  if (text.newCategories) {
    save.disabled = true;
    ok.addEventListener("change", () => { save.disabled = !ok.checked; });
    kids.push(
      el("p", { className: "wallets-warn", text: text.newCategories }),
      el("label", {}, ok, " These names are right"));
  }
  save.addEventListener("click", async () => {
    if (await call(() => App.SaveExport(v.AccountID, ok.checked))) confirm.hidden = false;
  });
  confirm.addEventListener("click", () => done(() => App.ConfirmExport(v.AccountID)));
  if (v.MaybeTransfers) kids.push(el("p", { className: "hint", text: v.MaybeTransfers }));
  kids.push(el("div", { className: "buttons spaced" }, save, confirm));
  panel.replaceChildren(...kids);
}

// closeView returns to the list and puts focus back on the wallet's button.
async function closeView() {
  const id = view.dataset.account ?? "";
  await show();
  list.querySelector<HTMLButtonElement>(`button.wallets-name[data-account="${CSS.escape(id)}"]`)?.focus();
}

async function openWallet(id: string) {
  const loaded = await call(() => Promise.all([App.WalletDetail(id), App.Accounts()]));
  if (!loaded) return;
  const [first, accounts] = loaded;
  const account = accounts.find((a) => a.ID === id);
  if (!account) return fail("This wallet no longer exists.");
  let d: WalletDetailView = first;
  view.dataset.account = d.AccountID;
  const filter: RowFilter = { notExported: false, uncategorized: false };
  const blocks = el("div", { className: "wallet-blocks" });
  const guide = el("section", { className: "rule-section wallet-backfill" });
  let askedNo = false; // "No, keep going back" only hides the question
  const drawGuide = () => {
    guide.replaceChildren(...backfillSection(id, d.Backfill, askedNo, () => { askedNo = true; drawGuide(); },
      () => reload(() => guide.querySelector("h2"))));
    guide.hidden = !hasBackfill(d.Backfill);
  };
  const dialogHost = el("div");
  // askRemove confirms removing the file b came from, then reloads the wallet.
  const askRemove = (b: StatementBlock, opener: HTMLElement) => {
    let busy = false;
    const ask = confirmDialog({
      label: "Remove statement file", opener, action: "Remove", body: [el("p", { text: removeFileText(b) })],
      onConfirm: async () => {
        if (busy) return;
        busy = true;
        try {
          toast(removedFile(await App.RemoveFile(b.FileSHA)));
          ask.close(false); // reload redraws the opener away
          await reload(() => null);
        } catch (err) {
          toastError(err);
        } finally {
          busy = false;
        }
      },
    });
    dialogHost.replaceChildren(ask.dialog);
    ask.open();
  };
  // drawBlocks shows the statements; with more than one year they sit in year
  // tabs, each year's blocks drawn when its tab is first picked.
  const drawBlocks = () => {
    const draw = (bs: StatementBlock[]) => bs.map((b) => blockView(b, filter, (r, cell) => editRow(r, cell,
      () => reload(() => blocks.querySelector(`button.wallet-edit[data-row="${r.ID}"]`))), askRemove));
    const years = groupByYear(d.Statements);
    const problems = d.Statements.filter((b) => b.Status === "red").length;
    let shown: number | undefined; // the statement Next problem last went to
    let tabbed: ReturnType<typeof sideTabs> | undefined;
    const jump = el("button", { type: "button", className: "wallet-jump", text: `Next problem (${problems})` });
    jump.addEventListener("click", () => {
      const p = nextProblem(years, shown);
      if (!p) return;
      shown = p.id;
      tabbed?.select(p.year);
      const h2 = blocks.querySelector<HTMLElement>(`[data-statement="${p.id}"] h2`);
      h2?.scrollIntoView({ block: "start" });
      h2?.focus();
    });
    // One toolbar line right above the list: the filters, then Next problem on the right.
    const toolbar = el("div", { className: "wallet-toolbar" }, filters, ...(problems > 0 ? [jump] : []));
    if (years.length === 0) return blocks.replaceChildren(el("p", { className: "hint", text: "No statements yet." }));
    if (years.length === 1) return blocks.replaceChildren(toolbar, ...draw(years[0].blocks));
    const key = `wallet-years-${id}`;
    const drawn = new Set<string>();
    const tabs = years.map((g) => ({ id: g.year, label: `${g.year} (${g.blocks.length})`, panel: el("div"), ...(g.red ? { mark: "has problems" } : {}) }));
    tabbed = sideTabs(key, "Statement years", tabs, {
      horizontal: true,
      initial: defaultYear(years, lastTab(key)),
      onPick: (year) => {
        if (drawn.has(year)) return;
        drawn.add(year);
        tabs.find((t) => t.id === year)!.panel.replaceChildren(...draw(years.find((g) => g.year === year)!.blocks));
      },
    });
    tabbed.root.firstElementChild!.after(toolbar); // under the year tabs, above the year's statements
    blocks.replaceChildren(tabbed.root);
  };
  // reload fetches the wallet again after an edit, keeping the filters, then
  // focuses what target finds, or the heading when it is gone.
  const reload = async (target: () => HTMLElement | null) => {
    const next = await call(() => App.WalletDetail(id));
    if (!next) return;
    d = next;
    pill.replaceWith(pill = statePill(d.State));
    drawGuide();
    drawBlocks();
    (target() ?? heading).focus();
  };
  const tick = (key: keyof RowFilter, text: string) => {
    const box = el("input", { type: "checkbox" });
    box.addEventListener("change", () => { filter[key] = box.checked; drawBlocks(); });
    return el("label", { className: "check" }, box, text);
  };
  const back = el("button", { type: "button", className: "wallet-back", text: "← Wallets" });
  back.addEventListener("click", closeView);
  const heading = el("h1", { text: d.Wallet, tabIndex: -1 });
  const filters = el("div", { className: "wallet-filters" },
    tick("notExported", "Only not exported"), tick("uncategorized", "Only uncategorized"));
  filters.setAttribute("role", "group");
  filters.setAttribute("aria-label", "Filters");
  let pill = statePill(d.State);
  const span = coverage(d.Statements);
  const balance = balanceText(d.Balance, d.Currency);
  const editSlot = el("div", { className: "wallets-form" });
  const edit = el("button", { type: "button", text: "Edit wallet" });
  edit.addEventListener("click", () => openForm(editSlot, formFromAccount(account), account, edit, () => openWallet(id)));
  const [remove, removeConfirm] = removeButton(App, account, closeView);
  view.replaceChildren(back,
    el("header", { className: "wallet-head" }, heading,
      pill,
      el("div", { className: "buttons wallet-tools" }, edit, remove),
      ...(balance ? [el("p", { className: "wallet-sub wallet-balance" }, `${balance.label}: `, el("strong", { text: balance.amount }),
        el("span", { className: balance.off ? "off" : "hint", text: ` ${balance.detail}` }))] : []),
      el("p", { className: "wallet-sub hint", text: span ? `${d.Currency} · ${span}` : d.Currency }),
      d.StartingAmount ? el("p", { className: "wallet-sub hint", text: startingAmountText(d.StartingAmount, d.Currency) }) : "",
      removeConfirm),
    editSlot, guide, el("section", { className: "rule-section" }, el("h2", { text: "Statements" }), blocks), dialogHost);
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
      el("div", { className: "buttons spaced" },
        button("Yes, this is the start", () => write(() => App.MarkFirstStatement(accountID, b.StatementID))),
        button("No, keep going back", dismiss)));
  }
  const offers: HTMLElement[] = [];
  if (b.Next) offers.push(button("The bank has nothing older", () => write(() => App.MarkNothingOlder(accountID, b.StatementID))));
  if (b.Marked) offers.push(button("Keep going back", () => write(() => App.ResumeBackfill(accountID))));
  if (offers.length > 0) out.push(el("div", { className: "buttons spaced" }, ...offers));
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
// keeps, and the arithmetic stack. Remove is left out when there is no file to remove,
// Open statement when finex kept no path.
function blockView(b: StatementBlock, filter: RowFilter, edit: (r: TxnRow, cell: HTMLElement) => void, remove: (b: StatementBlock, opener: HTMLElement) => void): HTMLElement {
  const rows = filterRows(b.Rows, filter);
  const table = rows.length > 0
    ? el("table", { className: "wallet-rows", "aria-label": `Rows from ${b.From} to ${b.To}` },
      headRow(["Date", "Description", "Category · Labels", "Exported", "Amount", ""]),
      el("tbody", {}, ...rows.map((r) => {
        const cell = el("td", {}, categoryText(r));
        const lock = editLock(r);
        const action = lock ? el("span", { className: "wallet-not-yet hint", text: lock })
          : el("button", { type: "button", className: "wallet-edit", text: "Edit", "aria-label": `Edit ${r.Date} ${r.Description}`, onclick: () => edit(r, cell) });
        if (!lock) action.dataset.row = String(r.ID);
        return el("tr", {},
          el("td", { className: "wallet-date", text: r.Date }),
          el("td", { text: r.Description }),
          cell,
          el("td", { className: r.Exported ? "wallet-date" : "wallet-not-yet hint", text: r.Exported || "Not yet" }),
          el("td", { className: "num", text: r.Amount }),
          el("td", {}, action));
      })))
    : el("p", { className: "hint", text: b.Rows.length > 0 ? "No rows match the filters." : "No rows in this statement." });
  const tag = el("span", { className: "pill", text: statusLabel(b.Status) });
  tag.dataset.status = b.Status;
  const removeBtn = el("button", { type: "button", text: "Remove", "aria-label": `Remove ${b.File}, ${b.From} to ${b.To}` });
  removeBtn.addEventListener("click", () => remove(b, removeBtn));
  const openBtn = el("button", { type: "button", text: "Open statement", "aria-label": `Open statement ${b.File}, ${b.From} to ${b.To}` });
  openBtn.addEventListener("click", () => whileDisabled(openBtn, () => App.OpenStored(b.FileSHA)));
  const section = el("section", { className: "group wallet-block" },
    el("header", {}, tag, el("h2", { tabIndex: -1 }, `${b.From} to ${b.To}`, el("span", { className: "wallet-file hint", text: ` · ${b.File}${b.Auto ? " · Added automatically" : ""}` })),
      ...(b.FileSHA ? [el("div", { className: "buttons" }, ...(b.CanOpen ? [openBtn] : []), removeBtn)] : [])),
    table, sumsTable(sumLines(b)),
    ...(b.Status === "accepted" && b.AcceptNote ? [el("p", { className: "wallet-note hint small", text: b.AcceptNote })] : []));
  section.dataset.statement = String(b.ID);
  return section;
}

// categoryText is a row's category and labels, or "Uncategorized".
function categoryText(r: TxnRow): HTMLElement {
  return r.Category ? el("span", { text: [r.Category, ...r.Labels].join(" · ") }) : el("span", { className: "wallet-none", text: "Uncategorized" });
}

// editRow swaps a row's category cell for a form: a category select and the
// label chips. Save sends the row's whole new state to Go, then reloads.
async function editRow(r: TxnRow, cell: HTMLElement, reload: () => Promise<void>) {
  let categories: string[], labels: string[];
  try {
    const [cats, usage] = await Promise.all([App.Categories(), App.LabelUsage()]);
    categories = cats;
    labels = usage.map((u) => u.Name);
  } catch (err) {
    toastError(err);
    return;
  }
  // A category no longer in the list stays pickable, so Save keeps it.
  const listed = r.Category && !categories.includes(r.Category) ? [...categories, r.Category] : categories;
  const pick = pickField({ id: `wallet-cat-${r.ID}`, label: "category", rank: (text) => suggest(text, listed, [], recent("category")), onChange: () => {} });
  pick.input.value = r.Category;
  pick.input.placeholder = "Uncategorized";
  pick.input.setAttribute("aria-label", "Category");
  const chips = chipField({ id: `wallet-edit-${r.ID}`, known: () => labels, onChange: () => {} });
  chips.set(r.Labels);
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

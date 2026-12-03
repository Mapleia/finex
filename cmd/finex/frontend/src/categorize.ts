// The categorize screen: review queue left, search and apply panel right.
// Text from Go goes in via textContent only.
import {
  initialSelection, visible, counts, toggleAll, selectedVisible, applyButtonText, canApply,
  emptyMatchesText, groupByWallet,
} from "./categorize-state.ts";
import { chipField } from "./chips.ts";
import { el } from "./dom.ts";
import { toast, toastError, errorText } from "./toast.ts";
import type { GoApp } from "./api.d.ts";
import type { ApplyRequest, MatchView } from "./models.d.ts";

const SEARCH_DELAY_MS = 200;

// check is a checkbox with its label text after it.
function check(text: string, input: HTMLInputElement) {
  return el("label", { className: "cz-check" }, input, " " + text);
}

// formRow is one row of the form grid: label, field, then an optional extra.
// cell is what fills the field column when it wraps the input.
function formRow(text: string, input: HTMLElement, extra: HTMLElement = el("span"), cell: HTMLElement = input) {
  return [el("label", { htmlFor: input.id, text: text }), cell, extra];
}

// described renders Description with the matched part in a <mark>, from
// Go's Before/Hit/After; without a hit it is the plain text.
function described(m: MatchView): (Node | string)[] {
  if (!m.Hit) return [m.Description];
  return [m.Before ?? "", el("mark", { text: m.Hit }), m.After ?? ""];
}

// emptyRow is a muted one-line row spanning the table.
function emptyRow(cols: number, text: string) {
  return el("tr", {}, el("td", { className: "cz-empty", colSpan: cols, text: text }));
}

/** The screen's controls, made once by mount. */
interface UI {
  queueCount: HTMLHeadingElement;
  queueList: HTMLUListElement;
  category: HTMLInputElement;
  datalist: HTMLDataListElement;
  addCategory: HTMLButtonElement;
  labels: ReturnType<typeof chipField>;
  similar: HTMLInputElement;
  mode: HTMLSelectElement;
  op: HTMLSelectElement;
  amount: HTMLInputElement;
  to: HTMLInputElement;
  and: HTMLSpanElement;
  only: HTMLInputElement;
  summary: HTMLSpanElement;
  all: HTMLInputElement;
  rows: HTMLTableSectionElement;
  remember: HTMLInputElement;
  apply: HTMLButtonElement;
  status: HTMLParagraphElement;
  rules: HTMLTableSectionElement;
  rulesCount: HTMLElement;
}

let app: GoApp, section: HTMLElement;
let queue: MatchView[] = [], matches: MatchView[] = [], categories: string[] = [], knownLabels: string[] = [], selection = new Set<number>();
let searchSeq = 0, searchTimer = 0, picked: number | null = null;
const closedWallets = new Set<string>(); // queue groups the user collapsed; survives reloads, not restarts
const ui = {} as UI; // filled by mount before anything reads it

export function mount(sec: HTMLElement, App: GoApp) {
  app = App;
  section = sec;
  ui.queueCount = el("h2");
  ui.queueList = el("ul", { className: "cz-queue" });
  ui.category = el("input", { type: "text", id: "cz-category", autocomplete: "off" });
  ui.category.setAttribute("list", "cz-categories");
  ui.datalist = el("datalist", { id: "cz-categories" });
  ui.addCategory = el("button", { type: "button", hidden: true, text: "Add to list" });
  ui.labels = chipField({ id: "cz-labels", known: () => knownLabels, onChange: () => renderControls() });
  ui.similar = el("input", { type: "text", id: "cz-similar" });
  ui.similar.setAttribute("aria-describedby", "cz-similar-hint");
  ui.mode = el("select", {}, el("option", { value: "contains", text: "contains" }), el("option", { value: "exact", text: "is exactly" }));
  ui.mode.setAttribute("aria-label", "Match mode");
  ui.op = el("select", { id: "cz-op" }, ...[["", "any amount"], ["=", "="], ["<", "<"], ["<=", "≤"], [">", ">"], [">=", "≥"], ["between", "between"]]
    .map(([value, text]) => el("option", { value, text })));
  ui.amount = el("input", { type: "text", inputMode: "decimal", size: 8, hidden: true });
  ui.to = el("input", { type: "text", inputMode: "decimal", size: 8, hidden: true });
  ui.and = el("span", { text: "and", hidden: true });
  ui.amount.setAttribute("aria-label", "Amount");
  ui.to.setAttribute("aria-label", "Upper amount");
  ui.only = el("input", { type: "checkbox" });
  ui.summary = el("span");
  ui.all = el("input", { type: "checkbox" });
  ui.all.setAttribute("aria-label", "Select all shown");
  ui.rows = el("tbody");
  ui.remember = el("input", { type: "checkbox" });
  ui.apply = el("button", { type: "button", className: "primary", disabled: true });
  ui.status = el("p", { className: "cz-status", role: "status" });
  ui.rules = el("tbody");
  ui.rulesCount = el("summary", { text: "Rules" });

  const table = el("table", { className: "cz-matches" },
    el("thead", {}, el("tr", {},
      el("th", {}, ui.all), el("th", { text: "Date" }), el("th", { text: "Account" }),
      el("th", { text: "Description" }), el("th", { className: "num", text: "Amount" }), el("th", { text: "Current" }))),
    ui.rows);

  section.append(
    el("div", { className: "cz-layout" },
      el("div", { className: "cz-left" }, ui.queueCount, ui.queueList),
      el("div", { className: "cz-right" },
        el("div", { className: "cz-form" },
          ...formRow("Category", ui.category, el("span", {}, ui.datalist, ui.addCategory)),
          ...formRow("Labels", ui.labels.input, el("span"), ui.labels.root),
          ...formRow("Description", ui.similar, el("span"), el("div", { className: "cz-match" }, ui.mode, ui.similar)),
          ...formRow("Amount", ui.op, el("span"), el("div", { className: "cz-match" }, ui.op, ui.amount, ui.and, ui.to,
            el("span", { className: "cz-hint", text: "either sign" }))),
          el("span"),
          el("p", { id: "cz-similar-hint", className: "cz-hint",
            text: "Finds the rows to update. With Remember as rule, future imports that match get the same category." }),
          el("span")),
        el("div", { className: "cz-counts" }, ui.summary, check("only uncategorized", ui.only)),
        el("div", { className: "cz-scroll" }, table),
        el("div", { className: "cz-apply" }, check("Remember as rule for future imports", ui.remember), ui.apply),
        ui.status)),
    el("details", { className: "cz-rules" }, ui.rulesCount,
      el("table", {}, el("thead", {}, el("tr", {},
        el("th", { text: "Match" }), el("th", { text: "Text" }), el("th", { text: "Amount" }), el("th", { text: "Category" }),
        el("th", { text: "Labels" }), el("th"))), ui.rules)));

  ui.similar.addEventListener("input", scheduleSearch);
  ui.mode.addEventListener("change", scheduleSearch);
  ui.op.addEventListener("change", () => {
    ui.amount.hidden = ui.op.value === "";
    ui.and.hidden = ui.to.hidden = ui.op.value !== "between";
    scheduleSearch();
  });
  ui.amount.addEventListener("input", scheduleSearch);
  ui.to.addEventListener("input", scheduleSearch);
  ui.only.addEventListener("change", renderMatches);
  ui.all.addEventListener("change", () => {
    toggleAll(selection, visible(matches, ui.only.checked), ui.all.checked);
    renderMatches();
  });
  ui.category.addEventListener("input", renderControls);
  ui.addCategory.addEventListener("click", () => run(addCategory));
  ui.apply.addEventListener("click", () => run(apply));
  renderAll();
}

export function show() {
  run(async () => {
    await Promise.all([loadCategories(), loadLabels(), loadQueue(), loadRules()]);
    if (ui.similar.value.trim()) await search();
  });
}

// run calls fn and shows any failure in the status line.
async function run(fn: () => Promise<void>) {
  try {
    await fn();
  } catch (err) {
    say(errorText(err), true);
  }
}

// say shows text in the status line; isError colours it as an error.
function say(text: string, isError = false) {
  ui.status.textContent = text;
  ui.status.classList.toggle("error", isError);
}

async function loadCategories() {
  categories = (await app.Categories()) ?? [];
  ui.datalist.replaceChildren(...categories.map((c) => el("option", { value: c })));
  renderControls();
}

// loadLabels fetches the labels used before, for suggestions. An app without
// App.Labels gives none.
async function loadLabels() {
  knownLabels = typeof app.Labels === "function" ? await app.Labels() : [];
}

async function loadQueue() {
  queue = await app.Queue();
  ui.queueCount.textContent = `Review queue · ${queue.length} left`;
  if (queue.length === 0) {
    ui.queueList.replaceChildren(el("li", { className: "cz-empty", text: "Nothing to review: every row has a category." }));
    return;
  }
  ui.queueList.replaceChildren(...groupByWallet(queue).map(({ wallet, rows }) => {
    const group = el("details", { open: !closedWallets.has(wallet) },
      el("summary", { text: `${wallet} · ${rows.length}` }),
      el("ul", {}, ...rows.map(queueRow)));
    group.addEventListener("toggle", () => {
      if (group.open) closedWallets.delete(wallet);
      else closedWallets.add(wallet);
    });
    return el("li", { className: "cz-group" }, group);
  }));
}

// queueRow is one pickable queue row; picking it fills the search and clears the form.
function queueRow(m: MatchView) {
  const pick = el("button", { type: "button", className: "cz-pick" },
    el("span", { text: m.Date }), " ", el("span", { className: "cz-desc", text: m.Description }), " ",
    el("span", { className: "num", text: m.Amount }));
  pick.setAttribute("aria-current", String(m.ID === picked));
  pick.addEventListener("click", () => {
    picked = m.ID;
    for (const b of ui.queueList.querySelectorAll(".cz-pick")) b.setAttribute("aria-current", String(b === pick));
    // A new row starts from an empty form, so nothing from the last row carries over.
    ui.category.value = "";
    ui.labels.clear();
    ui.remember.checked = false;
    ui.similar.value = m.Description;
    run(search);
  });
  return el("li", {}, pick);
}

async function loadRules() {
  const rules = await app.Rules();
  ui.rulesCount.textContent = `Rules · ${rules.length}`;
  if (rules.length === 0) {
    ui.rules.replaceChildren(emptyRow(6, "No rules yet. Tick Remember as rule when you apply."));
    return;
  }
  ui.rules.replaceChildren(...rules.map((r) => {
    const remove = el("button", { type: "button", text: "Remove" });
    remove.addEventListener("click", () => run(async () => {
      await app.RemoveRule(r.ID);
      // The rule's rows fall to the next rule or back to the queue.
      await Promise.all([loadQueue(), loadRules(), search()]);
    }));
    return el("tr", {}, el("td", { text: r.Mode }), el("td", { text: r.Pattern }), el("td", { text: r.Amount }),
      el("td", { text: r.Category }), el("td", { text: r.Labels.join(", ") }), el("td", {}, remove));
  }));
}

// typingOp is the amount condition to search with while the amounts are
// still being typed: none until there is an amount, and "between" counts
// from the first amount until the second is typed. Apply sends the fields as
// they are, so Go refuses an unfinished condition there.
function typingOp(): string {
  if (!ui.amount.value.trim()) return "";
  return ui.op.value === "between" && !ui.to.value.trim() ? ">=" : ui.op.value;
}

function scheduleSearch() {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => run(search), SEARCH_DELAY_MS);
}

// search asks Go for the matches of the Description box. A blank box shows none.
async function search() {
  const seq = ++searchSeq;
  const text = ui.similar.value;
  const found = text.trim() ? await app.Search(text, ui.mode.value, typingOp(), ui.amount.value, ui.to.value) : [];
  if (seq !== searchSeq) return; // a newer search is on its way
  matches = found;
  selection = initialSelection(matches);
  renderMatches();
}

async function addCategory() {
  const name = ui.category.value.trim();
  try {
    await app.AddCategory(name);
  } catch (err) {
    ui.category.focus();
    toastError(err);
    return;
  }
  ui.category.value = name;
  await loadCategories();
  say(`Added "${name}" to your categories.`);
}

// fixFirst sends the user to the field that stops Apply, with a toast saying why.
function fixFirst(input: HTMLInputElement, text: string) {
  input.focus();
  toast(text, { error: true });
}

async function apply() {
  const name = ui.category.value.trim();
  if (name && !categories.includes(name)) {
    ui.category.value = "";
    renderControls();
    return fixFirst(ui.category, `'${name}' isn't one of your categories. Pick one from the list, or add it first.`);
  }
  ui.labels.flush(); // leftover typed text becomes a label; a chip's × removes a mistake
  const shown = visible(matches, ui.only.checked);
  const req: ApplyRequest = {
    Text: ui.similar.value,
    Mode: ui.mode.value,
    Op: ui.op.value,
    Amount: ui.amount.value,
    To: ui.to.value,
    IDs: selectedVisible(selection, shown).map((m) => m.ID),
    Category: ui.category.value.trim(),
    Labels: ui.labels.values(),
    Remember: ui.remember.checked,
  };
  ui.apply.disabled = true;
  try {
    const res = await app.Apply(req);
    say(res.Message + (res.RuleSaved ? " Rule saved." : ""));
  } catch (err) {
    toastError(err);
  } finally {
    await Promise.all([loadQueue(), loadRules(), loadLabels(), search()]);
  }
}

function renderAll() {
  renderMatches();
  renderControls();
}

function renderMatches() {
  const c = counts(matches);
  const shown = visible(matches, ui.only.checked);
  ui.summary.textContent = `${c.total} matches · ${c.uncategorized} uncategorized · ${c.categorized} already categorized`;
  ui.all.checked = shown.length > 0 && shown.every((m) => selection.has(m.ID));
  ui.all.disabled = shown.length === 0;
  if (shown.length === 0) {
    ui.rows.replaceChildren(emptyRow(6, emptyMatchesText(ui.similar.value, matches.length)));
    renderControls();
    return;
  }
  ui.rows.replaceChildren(...shown.map((m) => {
    const tick = el("input", { type: "checkbox", checked: selection.has(m.ID) });
    tick.setAttribute("aria-label", `Select ${m.Description}`);
    tick.addEventListener("change", () => {
      if (tick.checked) selection.add(m.ID);
      else selection.delete(m.ID);
      renderMatches();
    });
    const current = [m.Category, ...m.Labels].filter(Boolean).join(" · ");
    const row = el("tr", { className: m.Category ? "cz-done" : "" },
      el("td", {}, tick), el("td", { text: m.Date }), el("td", { text: m.Wallet }),
      el("td", {}, ...described(m)), el("td", { className: "num", text: m.Amount }),
      el("td", { text: current || "—" }));
    if (m.Exported) row.lastElementChild!.append(el("span", { className: "cz-exported", text: "In Spendee" }));
    return row;
  }));
  renderControls();
}

function renderControls() {
  const category = ui.category.value.trim();
  const labels = ui.labels.withTyped();
  const n = selectedVisible(selection, visible(matches, ui.only.checked)).length;
  const unknown = category !== "" && !categories.includes(category);
  ui.addCategory.hidden = !unknown;
  ui.apply.textContent = applyButtonText(category, labels, n);
  ui.apply.disabled = !canApply(category, labels, n);
}

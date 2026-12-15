// The categorize screen: review queue left, search and apply panel right.
// Text from Go goes in via textContent only.
import {
  initialSelection, tickable, suggest, visible, counts, toggleAll, selectedVisible, applyButtonText, canApply,
  emptyMatchesText, groupByWallet, typingOp, suggestionLine, redundantText, splitSuggestions,
} from "./categorize-state.ts";
import { chipField, pickField } from "./chips.ts";
import { confirmBox } from "./confirm.ts";
import { count } from "./count.ts";
import { recent, remember } from "./recent.ts";
import { el } from "./dom.ts";
import { tip } from "./tips.ts";
import { toast, toastError, errorText } from "./toast.ts";
import type { GoApp } from "./api.d.ts";
import type { ApplyRequest, ApplyView, MatchView, SuggestionView } from "./models.d.ts";

const SEARCH_DELAY_MS = 200;

// check is a checkbox with its label text after it.
function check(text: string, input: HTMLInputElement) {
  return el("label", { className: "check" }, input, " " + text);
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
  return [m.Before, el("mark", { text: m.Hit }), m.After];
}

// emptyRow is a muted one-line row spanning the table.
function emptyRow(cols: number, text: string) {
  return el("tr", {}, el("td", { className: "empty-line", colSpan: cols, text: text }));
}

/** The screen's controls, made once by mount. */
interface UI {
  queueCount: HTMLHeadingElement;
  queueList: HTMLUListElement;
  category: HTMLInputElement;
  categoryField: ReturnType<typeof pickField>;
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
  offer: HTMLDivElement;
  rules: HTMLTableSectionElement;
  rulesCount: HTMLElement;
  suggested: HTMLUListElement;
  suggestedCount: HTMLElement;
  dismissed: HTMLUListElement;
  dismissedCount: HTMLElement;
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
  ui.categoryField = pickField({ id: "cz-category", label: "category", rank: (text) => suggest(text, categories, [], recent("category")), onChange: () => renderControls() });
  ui.category = ui.categoryField.input;
  ui.addCategory = el("button", { type: "button", hidden: true, text: "Add to list" });
  ui.labels = chipField({ id: "cz-labels", known: () => knownLabels, onChange: () => renderControls() });
  ui.similar = el("input", { type: "text", id: "cz-similar" });
  ui.similar.setAttribute("aria-describedby", "tip-categorize-matching");
  ui.mode = el("select", {}, el("option", { value: "contains", text: "contains" }), el("option", { value: "exact", text: "is exactly" }));
  ui.mode.setAttribute("aria-label", "Match mode");
  ui.op = el("select", { id: "cz-op" }, ...[["", "any amount"], ["=", "="], ["<", "<"], ["<=", "≤"], [">", ">"], [">=", "≥"], ["between", "between"]]
    .map(([value, text]) => el("option", { value, text })));
  ui.amount = el("input", { type: "number", min: "0", step: "0.01", disabled: true });
  ui.to = el("input", { type: "number", min: "0", step: "0.01", hidden: true });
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
  ui.offer = el("div");
  ui.rules = el("tbody");
  ui.rulesCount = el("summary", { text: "Rules" });
  ui.suggested = el("ul", { className: "cz-sugg" });
  ui.suggestedCount = el("summary", { text: "Suggested rules" });
  ui.dismissed = el("ul", { className: "cz-sugg" });
  ui.dismissedCount = el("summary", { text: "Dismissed" });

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
          ...formRow("Category", ui.category, el("span", {}, ui.addCategory), ui.categoryField.root),
          ...formRow("Labels", ui.labels.input, el("span"), ui.labels.root),
          ...formRow("Description", ui.similar, el("span"), el("div", { className: "cz-match" }, ui.mode, ui.similar)),
          ...formRow("Amount", ui.op, el("span"), el("div", { className: "cz-match" }, ui.op, ui.amount, ui.and, ui.to,
            el("span", { className: "hint small", text: "either sign" }))),
          el("span"),
          tip("categorize-matching", "How rows are found", "Finds the rows to update. With Remember as rule, future imports that match get the same category."),
          el("span")),
        el("div", { className: "cz-counts" }, ui.summary, check("only uncategorized", ui.only)),
        el("div", { className: "cz-scroll" }, table),
        el("div", { className: "cz-apply" }, check("Remember as rule for future imports", ui.remember), ui.apply),
        ui.status, ui.offer)),
    el("details", { className: "group cz-rules" }, ui.suggestedCount, ui.suggested,
      el("details", { className: "cz-dismissed" }, ui.dismissedCount, ui.dismissed)),
    el("details", { className: "group cz-rules" }, ui.rulesCount,
      el("table", {}, el("thead", {}, el("tr", {},
        el("th", { text: "Match" }), el("th", { text: "Text" }), el("th", { text: "Amount" }), el("th", { text: "Category" }),
        el("th", { text: "Labels" }), el("th"))), ui.rules)));

  ui.similar.addEventListener("input", scheduleSearch);
  ui.mode.addEventListener("change", scheduleSearch);
  ui.op.addEventListener("change", () => {
    showAmounts();
    scheduleSearch();
  });
  ui.amount.addEventListener("input", scheduleSearch);
  ui.to.addEventListener("input", scheduleSearch);
  ui.only.addEventListener("change", renderMatches);
  ui.all.addEventListener("change", () => {
    toggleAll(selection, visible(matches, ui.only.checked), ui.all.checked);
    renderMatches();
  });
  ui.addCategory.addEventListener("click", () => run(addCategory));
  ui.apply.addEventListener("click", () => run(apply));
  renderMatches();
}

// showAmounts enables the amount field for any condition and shows the upper
// one only for "between".
function showAmounts() {
  ui.amount.disabled = ui.op.value === "";
  ui.and.hidden = ui.to.hidden = ui.op.value !== "between";
}

export function show() {
  run(async () => {
    await Promise.all([loadCategories(), loadLabels(), loadQueue(), loadRules(), loadSuggestions()]);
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

// runToasting calls fn and toasts any failure: a problem the user can fix.
async function runToasting(fn: () => Promise<void>) {
  try {
    await fn();
  } catch (err) {
    toastError(err);
  }
}

// say shows text in the status line; isError colours it as an error.
function say(text: string, isError = false) {
  ui.status.textContent = text;
  ui.status.classList.toggle("error", isError);
}

async function loadCategories() {
  categories = await app.Categories();
  renderControls();
}

// loadLabels fetches the labels used before, for suggestions.
async function loadLabels() {
  knownLabels = (await app.LabelUsage()).map((u) => u.Name);
}

async function loadQueue() {
  queue = await app.Queue();
  ui.queueCount.textContent = `Review queue · ${queue.length} left`;
  if (queue.length === 0) {
    ui.queueList.replaceChildren(el("li", { className: "empty-line", text: "Nothing to review: every row has a category." }));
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
  const pick = el("button", { type: "button", className: "row-button cz-pick" },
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

// showAllSuggestions is whether the list also shows suggestions that catch no uncategorized row.
let showAllSuggestions = false;

// loadSuggestions lists the suggested rules and the dismissed ones.
async function loadSuggestions() {
  const [suggestions, hidden] = await Promise.all([app.Suggestions(), app.Dismissed()]);
  const { catching, more } = splitSuggestions(suggestions);
  ui.suggestedCount.textContent = `Suggested rules · ${catching.length}`;
  const lines: HTMLElement[] = suggestions.length === 0
    ? [el("li", { className: "empty-line", text: "No suggestions yet. They appear once 3 or more categorized rows share a word." })]
    : catching.length === 0 ? [el("li", { className: "empty-line", text: "None would catch an uncategorized row right now." })] : [];
  lines.push(...catching.map(suggestionRow), ...(showAllSuggestions ? more.map(suggestionRow) : []));
  if (more.length) {
    const toggle = el("button", { type: "button", className: "cz-more",
      text: showAllSuggestions ? "Show fewer" : `Show ${more.length} more` });
    toggle.addEventListener("click", () => { showAllSuggestions = !showAllSuggestions; runToasting(loadSuggestions); });
    lines.push(el("li", {}, toggle));
  }
  ui.suggested.replaceChildren(...lines);
  ui.dismissedCount.textContent = `Dismissed · ${hidden.length}`;
  ui.dismissed.replaceChildren(...(hidden.length === 0
    ? [el("li", { className: "empty-line", text: "Nothing dismissed." })]
    : hidden.map((d) => {
      const restore = el("button", { type: "button", text: "Restore", "aria-label": `Restore suggestion ${d.Pattern}` });
      restore.addEventListener("click", () => runToasting(async () => {
        await app.RestoreSuggestion(d.Pattern, d.Category);
        await loadSuggestions();
      }));
      return el("li", { className: "cz-sline" }, el("span", { text: `"${d.Pattern}" → ${d.Category}` }), restore);
    })));
}

// suggestionRow is one suggestion: click to fill the form, × to dismiss.
function suggestionRow(s: SuggestionView) {
  const use = el("button", { type: "button", className: "row-button cz-use", text: suggestionLine(s) });
  use.addEventListener("click", () => {
    picked = null;
    for (const b of ui.queueList.querySelectorAll(".cz-pick")) b.setAttribute("aria-current", "false");
    ui.mode.value = "contains";
    ui.similar.value = s.Pattern;
    ui.category.value = s.Category;
    ui.labels.clear();
    ui.op.value = ui.amount.value = ui.to.value = "";
    showAmounts();
    renderControls();
    run(search);
  });
  const dismiss = el("button", { type: "button", className: "cz-x", text: "×", "aria-label": `Dismiss suggestion ${s.Pattern}` });
  const row = el("li", { className: "cz-sline" }, use, dismiss);
  dismiss.addEventListener("click", () => {
    // Position among the × buttons, since other lines (the empty note, the toggle) have none.
    const at = [...ui.suggested.querySelectorAll(".cz-x")].indexOf(dismiss);
    row.remove();
    runToasting(async () => {
      try {
        await app.DismissSuggestion(s.Pattern, s.Category);
      } finally {
        await loadSuggestions();
        // Focus the next line's ×, or the summary when none is left.
        (ui.suggested.querySelectorAll<HTMLElement>(".cz-x")[at] ?? ui.suggestedCount).focus();
      }
    });
  });
  return row;
}

// offerRemoval asks whether to remove the older rules the saved rule covers.
function offerRemoval(pattern: string, res: ApplyView) {
  const confirm = confirmBox({
    // Apply may be disabled after an Apply; Remember stays focusable.
    label: "Remove covered rules", opener: ui.remember, action: "Remove them", cancel: "Keep",
    body: [el("p", { text: redundantText(pattern, res.Redundant) })],
    onConfirm: () => runToasting(async () => {
      try {
        await app.RemoveRedundant(res.RuleID, res.Redundant.map((r) => r.ID));
        say(`Removed ${count(res.Redundant.length, "rule", "rules")}.`);
      } finally {
        ui.offer.replaceChildren();
        await Promise.all([loadQueue(), loadRules(), loadSuggestions(), search()]);
      }
    }),
  });
  ui.offer.replaceChildren(confirm.box);
  confirm.open();
}

function scheduleSearch() {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => run(search), SEARCH_DELAY_MS);
}

// search asks Go for the matches of the Description box. A blank box shows none.
async function search() {
  const seq = ++searchSeq;
  const text = ui.similar.value;
  const found = text.trim() ? await app.Search(text, ui.mode.value, typingOp(ui.op.value, ui.amount.value, ui.to.value), ui.amount.value, ui.to.value) : [];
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
  ui.offer.replaceChildren();
  let offered: ApplyView | null = null;
  try {
    const res = await app.Apply(req);
    remember("category", [req.Category]);
    remember("labels", req.Labels);
    say(res.Message + (res.RuleSaved ? " Rule saved." : ""));
    if (res.Redundant.length) offered = res;
  } catch (err) {
    toastError(err);
  } finally {
    await Promise.all([loadQueue(), loadRules(), loadLabels(), loadSuggestions(), search()]);
  }
  if (offered) offerRemoval(req.Text.trim(), offered);
}

function renderMatches() {
  const c = counts(matches);
  const shown = visible(matches, ui.only.checked);
  ui.summary.textContent = `${c.total} matches · ${c.uncategorized} uncategorized · ${c.categorized} already categorized`;
  const open = shown.filter(tickable);
  ui.all.checked = open.length > 0 && open.every((m) => selection.has(m.ID));
  ui.all.disabled = open.length === 0;
  ui.rows.replaceChildren(...(shown.length === 0 ? [emptyRow(6, emptyMatchesText(ui.similar.value, matches.length))] : shown.map((m) => {
    const tick = el("input", { type: "checkbox", checked: tickable(m) && selection.has(m.ID), disabled: !tickable(m) });
    tick.setAttribute("aria-label", `Select ${m.Description}`);
    tick.addEventListener("change", () => {
      if (tick.checked) selection.add(m.ID);
      else selection.delete(m.ID);
      renderMatches();
    });
    const current = [m.Category, ...m.Labels].filter(Boolean).join(" · ");
    const row = el("tr", { className: m.Category ? "hint" : "" },
      el("td", {}, tick), el("td", { text: m.Date }), el("td", { text: m.Wallet }),
      el("td", {}, ...described(m)), el("td", { className: "num", text: m.Amount }),
      el("td", { text: current || "—" }));
    if (m.Exported) row.lastElementChild!.append(el("span", { className: "cz-exported", text: "Exported" }));
    if (m.Paired) row.lastElementChild!.append(el("span", { className: "cz-exported", text: "Paired" }));
    return row;
  })));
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

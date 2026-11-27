// The categorize screen: review queue left, search and apply panel right.
// Text from Go goes in via textContent only.
import {
  initialSelection, visible, counts, toggleAll, selectedVisible, parseLabels, applyButtonText, canApply,
} from "./categorize-state.js";

const SEARCH_DELAY_MS = 200;

function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  return node;
}

function labeled(text, input) {
  return el("label", {}, text + " ", input);
}

let app, section;
let queue = [], matches = [], categories = [], selection = new Set();
let searchSeq = 0, searchTimer = 0;
const ui = {};

export function mount(sec, App) {
  app = App;
  section = sec;
  ui.queueCount = el("h3");
  ui.queueList = el("ul", { className: "cz-queue" });
  ui.category = el("input", { type: "text", autocomplete: "off" });
  ui.category.setAttribute("list", "cz-categories");
  ui.datalist = el("datalist", { id: "cz-categories" });
  ui.addCategory = el("button", { type: "button", hidden: true, textContent: "Add to list" });
  ui.labels = el("input", { type: "text", placeholder: "e.g. Acme, Maple Life" });
  ui.similar = el("input", { type: "text" });
  ui.mode = el("select", {}, el("option", { value: "contains", textContent: "contains" }), el("option", { value: "exact", textContent: "exact" }));
  ui.mode.setAttribute("aria-label", "Match mode");
  ui.only = el("input", { type: "checkbox" });
  ui.summary = el("span");
  ui.all = el("input", { type: "checkbox" });
  ui.rows = el("tbody");
  ui.remember = el("input", { type: "checkbox" });
  ui.apply = el("button", { type: "button", className: "primary", disabled: true });
  ui.status = el("p", { className: "cz-status", role: "status" });
  ui.rules = el("tbody");
  ui.rulesCount = el("summary");

  const table = el("table", { className: "cz-matches" },
    el("thead", {}, el("tr", {},
      el("th", { textContent: "" }), el("th", { textContent: "Date" }), el("th", { textContent: "Account" }),
      el("th", { textContent: "Description" }), el("th", { className: "num", textContent: "Amount" }), el("th", { textContent: "Current" }))),
    ui.rows);

  section.append(
    el("div", { className: "cz-layout" },
      el("div", { className: "cz-left" }, ui.queueCount, ui.queueList),
      el("div", { className: "cz-right" },
        el("div", { className: "cz-field" }, labeled("Category", ui.category), ui.datalist, ui.addCategory),
        el("div", { className: "cz-field" }, labeled("Labels", ui.labels)),
        el("div", { className: "cz-field" }, labeled("Similar", ui.similar), ui.mode, labeled("only uncategorized", ui.only)),
        el("div", { className: "cz-counts" }, ui.summary, labeled("select all", ui.all)),
        el("div", { className: "cz-scroll" }, table),
        el("div", { className: "cz-field" }, labeled("Remember as rule for future imports", ui.remember)),
        ui.apply, ui.status)),
    el("details", { className: "cz-rules" }, ui.rulesCount,
      el("table", {}, el("thead", {}, el("tr", {},
        el("th", { textContent: "Match" }), el("th", { textContent: "Text" }), el("th", { textContent: "Category" }),
        el("th", { textContent: "Labels" }), el("th"))), ui.rules)));

  ui.similar.addEventListener("input", scheduleSearch);
  ui.mode.addEventListener("change", scheduleSearch);
  ui.only.addEventListener("change", renderMatches);
  ui.all.addEventListener("change", () => {
    toggleAll(selection, visible(matches, ui.only.checked), ui.all.checked);
    renderMatches();
  });
  ui.category.addEventListener("input", renderControls);
  ui.labels.addEventListener("input", renderControls);
  ui.addCategory.addEventListener("click", () => run(addCategory));
  ui.apply.addEventListener("click", () => run(apply));
  renderAll();
}

export function show() {
  run(async () => {
    await Promise.all([loadCategories(), loadQueue(), loadRules()]);
    if (ui.similar.value.trim()) await search();
  });
}

// run calls fn and shows any failure in the status line.
async function run(fn) {
  try {
    await fn();
  } catch (err) {
    say(String(err), true);
  }
}

// say shows text in the status line; isError colours it as an error.
function say(text, isError = false) {
  ui.status.textContent = text;
  ui.status.classList.toggle("error", isError);
}

async function loadCategories() {
  categories = (await app.Categories()) ?? [];
  ui.datalist.replaceChildren(...categories.map((c) => el("option", { value: c })));
  renderControls();
}

async function loadQueue() {
  queue = (await app.Queue()) ?? [];
  ui.queueCount.textContent = `Review queue · ${queue.length} left`;
  ui.queueList.replaceChildren(...queue.map((m) => {
    const pick = el("button", { type: "button", className: "cz-pick", textContent: `${m.Date}  ${m.Description}  ${m.Amount}` });
    pick.addEventListener("click", () => {
      ui.similar.value = m.Description;
      run(search);
    });
    return el("li", {}, pick);
  }));
}

async function loadRules() {
  const rules = (await app.Rules()) ?? [];
  ui.rulesCount.textContent = `Rules · ${rules.length}`;
  ui.rules.replaceChildren(...rules.map((r) => {
    const remove = el("button", { type: "button", textContent: "Remove" });
    remove.addEventListener("click", () => run(async () => {
      await app.RemoveRule(r.ID);
      await loadRules();
    }));
    return el("tr", {}, el("td", { textContent: r.Mode }), el("td", { textContent: r.Pattern }),
      el("td", { textContent: r.Category }), el("td", { textContent: (r.Labels ?? []).join(", ") }), el("td", {}, remove));
  }));
}

function scheduleSearch() {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => run(search), SEARCH_DELAY_MS);
}

// search asks Go for the matches of the Similar box. A blank box shows none.
async function search() {
  const seq = ++searchSeq;
  const text = ui.similar.value;
  const found = text.trim() ? (await app.Search(text, ui.mode.value)) ?? [] : [];
  if (seq !== searchSeq) return; // a newer search is on its way
  matches = found;
  selection = initialSelection(matches);
  renderMatches();
}

async function addCategory() {
  const name = ui.category.value.trim();
  await app.AddCategory(name);
  ui.category.value = name;
  await loadCategories();
  say(`Added "${name}" to your categories.`);
}

async function apply() {
  const shown = visible(matches, ui.only.checked);
  const req = {
    Text: ui.similar.value,
    Mode: ui.mode.value,
    IDs: selectedVisible(selection, shown).map((m) => m.ID),
    Category: ui.category.value.trim(),
    Labels: parseLabels(ui.labels.value),
    Remember: ui.remember.checked,
  };
  ui.apply.disabled = true;
  try {
    const res = await app.Apply(req);
    say(res.Message + (res.RuleSaved ? " Rule saved." : ""));
  } finally {
    await Promise.all([loadQueue(), loadRules(), search()]);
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
  ui.rows.replaceChildren(...shown.map((m) => {
    const tick = el("input", { type: "checkbox", checked: selection.has(m.ID) });
    tick.setAttribute("aria-label", `Select ${m.Description}`);
    tick.addEventListener("change", () => {
      if (tick.checked) selection.add(m.ID);
      else selection.delete(m.ID);
      renderMatches();
    });
    const current = [m.Category, ...(m.Labels ?? [])].filter(Boolean).join(" · ");
    const row = el("tr", { className: m.Category ? "cz-done" : "" },
      el("td", {}, tick), el("td", { textContent: m.Date }), el("td", { textContent: m.Wallet }),
      el("td", { textContent: m.Description }), el("td", { className: "num", textContent: m.Amount }),
      el("td", { textContent: current || "—" }));
    if (m.Exported) row.lastChild.append(el("span", { className: "cz-exported", textContent: " in Spendee" }));
    return row;
  }));
  renderControls();
}

function renderControls() {
  const category = ui.category.value.trim();
  const labels = parseLabels(ui.labels.value);
  const n = selectedVisible(selection, visible(matches, ui.only.checked)).length;
  const unknown = category !== "" && !categories.includes(category);
  ui.addCategory.hidden = !unknown;
  ui.apply.textContent = applyButtonText(category, labels, n);
  ui.apply.disabled = unknown || !canApply(category, labels, n);
}

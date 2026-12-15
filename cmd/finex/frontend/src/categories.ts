// The category and label usage tables, the first two tabs of Settings. Both are drawn by
// usage-table.ts; each row has View (the rows behind it) and, for what the user may change,
// Rename and Delete. Text from Go only ever goes in via textContent, never innerHTML.
import { addEdits, deleteCategoryText, deleteEdits, deleteLabelText, deletedText, exportedNote, renameEdits, TRANSFER } from "./categories-state.ts";
import { confirmBox, infoDialog } from "./confirm.ts";
import { count } from "./count.ts";
import { el } from "./dom.ts";
import { toast, toastError } from "./toast.ts";
import { rowsTable, usageTable } from "./usage-table.ts";
import type { Kind } from "./usage-table.ts";
import type { GoApp } from "./api.d.ts";
import type { CategoryEdit, UsageView } from "./models.d.ts";

const EMPTY_LABELS = "No labels yet. Labels you add on Categorize show here.";
const EMPTY_CATEGORIES = "No categories yet. Add the ones you use. The Categorize screen only offers these.";

let app: GoApp, categoriesHost: HTMLElement, labelsHost: HTMLElement;
let categoryUsage: UsageView[] = [], labelUsage: UsageView[] = [];
let renaming = ""; // the category whose name is an input now; "" for none
let busy = false;

/** mount remembers the two section elements the tables render into. */
export function mount(categoriesSection: HTMLElement, labelsSection: HTMLElement, a: GoApp) {
  app = a;
  categoriesHost = categoriesSection;
  labelsHost = labelsSection;
}

/** show reloads both tables and renders them. */
export async function show() {
  renaming = "";
  await load();
  renderCategories();
  renderLabels();
}

// load refreshes both tables' data; a failure is toasted and the old table stays.
async function load() {
  try {
    [categoryUsage, labelUsage] = await Promise.all([app.CategoryUsage(), app.LabelUsage()]);
  } catch (err) {
    toastError(err);
  }
}

const renderCategories = () => categoriesHost.replaceChildren(...categoriesSection());
const renderLabels = () => labelsHost.replaceChildren(...labelsSection());

// focusButton puts focus on the button in host that has this aria-label, if it is there.
function focusButton(host: HTMLElement, label: string) {
  [...host.querySelectorAll("button")].find((b) => b.getAttribute("aria-label") === label)?.focus();
}

// viewRows lists the rows behind a category or label in a modal dialog; opener gets focus back.
async function viewRows(kind: Kind, name: string, opener: HTMLElement) {
  if (busy) return;
  busy = true;
  try {
    const rows = await app.RowsWith(kind, name);
    const host = kind === "category" ? categoriesHost : labelsHost;
    const d = infoDialog({
      label: `${name}: ${count(rows.length, "row", "rows")}`, opener,
      body: [rows.length ? rowsTable(kind, rows) : el("p", { className: "empty", text: "No rows." })],
    });
    d.dialog.addEventListener("close", () => d.dialog.remove());
    host.append(d.dialog);
    d.open();
  } catch (err) {
    toastError(err);
  } finally {
    busy = false;
  }
}

// confirmRow is the confirm row under an item, shown by its Delete button.
function confirmRow(label: string, opener: HTMLElement, body: HTMLElement[], onConfirm: () => void) {
  const host = el("tr", { className: "confirm-row" });
  const confirm = confirmBox({ label, opener, host, action: "Delete", onConfirm, body });
  host.append(el("td", { colSpan: 5 }, confirm.box));
  opener.addEventListener("click", confirm.open);
  return host;
}

function categoriesSection(): HTMLElement[] {
  const list = categoryUsage.map((u) => u.Name);
  const add = el("input", {
    type: "text", placeholder: "New category…", "aria-label": "New category",
    onkeydown: (e) => {
      if ((e as KeyboardEvent).key !== "Enter") return;
      e.preventDefault();
      void addCategory(add.value);
    },
  });
  const addBtn = el("button", { type: "button", text: "Add", onclick: () => addCategory(add.value) });
  const foot = el("tr", { className: "add-row" }, el("td", { colSpan: 4 }, add), el("td", { className: "actions" }, addBtn));
  const table = usageTable({
    kind: "category", items: categoryUsage, onView: (u, opener) => viewRows("category", u.Name, opener),
    name: (u) => (renaming === u.Name ? renameInput(u.Name) : u.Name),
    actions: (u) => {
      if (u.Name === TRANSFER) return { buttons: [] }; // built in: Go refuses to rename or remove it
      if (renaming === u.Name) return { buttons: renameButtons(u.Name) };
      const rename = el("button", { type: "button", text: "Rename", "aria-label": `Rename category ${u.Name}`, onclick: () => startRename(u.Name) });
      const del = el("button", { type: "button", text: "Delete", "aria-label": `Delete category ${u.Name}` });
      return {
        buttons: [rename, del],
        rows: [confirmRow(`Delete category ${u.Name}`, del, [el("p", { text: deleteCategoryText(u) })], () => saveCategories(deleteEdits(list, u.Name)))],
      };
    },
    foot: [foot],
  });
  return [
    el("h2", { text: "Categories" }),
    ...(list.length ? [] : [el("p", { className: "empty", text: EMPTY_CATEGORIES })]),
    table,
  ];
}

// renameInput is the category's name cell while it is being renamed: Enter saves, Escape cancels.
function renameInput(was: string) {
  return el("input", {
    type: "text", value: was, className: "rename", "aria-label": `New name for category ${was}`,
    onkeydown: (e) => {
      const key = (e as KeyboardEvent).key;
      if (key === "Enter") {
        e.preventDefault();
        void saveRename(was, (e.target as HTMLInputElement).value);
      } else if (key === "Escape") {
        cancelRename(was);
      }
    },
  });
}

function renameButtons(was: string): HTMLElement[] {
  const value = () => categoriesHost.querySelector<HTMLInputElement>("input.rename")?.value ?? was;
  return [
    el("button", { type: "button", className: "primary", text: "Save", "aria-label": `Save new name for category ${was}`, onclick: () => saveRename(was, value()) }),
    el("button", { type: "button", text: "Cancel", "aria-label": `Cancel renaming category ${was}`, onclick: () => cancelRename(was) }),
  ];
}

function startRename(name: string) {
  renaming = name;
  renderCategories();
  categoriesHost.querySelector<HTMLInputElement>("input.rename")?.select();
}

function cancelRename(name: string) {
  renaming = "";
  renderCategories();
  focusButton(categoriesHost, `Rename category ${name}`);
}

async function saveRename(was: string, name: string) {
  if (name.trim() === was) return cancelRename(was);
  const ok = await saveCategories(renameEdits(categoryUsage.map((u) => u.Name), was, name), `Renamed ${was} to ${name.trim()}.`);
  focusButton(categoriesHost, `Rename category ${ok ? name.trim() : was}`);
}

// addCategory adds name; Go refuses a blank or repeated one. A refused name stays in the field.
async function addCategory(name: string) {
  const ok = await saveCategories(addEdits(categoryUsage.map((u) => u.Name), name), `Added ${name.trim()}.`);
  const field = categoriesHost.querySelector<HTMLInputElement>(".add-row input");
  if (!ok && field) field.value = name;
  field?.focus();
}

// saveCategories sends one edit of the list through SaveCategories and redraws; it toasts done,
// else Go's message (a delete's counts), or the error with the table as it was. It reports whether the save went through.
async function saveCategories(edits: CategoryEdit[], done?: string): Promise<boolean> {
  if (busy) return false;
  busy = true;
  let ok = false;
  try {
    const message = await app.SaveCategories(edits);
    toast(done ?? message);
    ok = true;
  } catch (err) {
    toastError(err);
  }
  renaming = "";
  busy = false;
  await load();
  renderCategories();
  return ok;
}

function labelsSection(): HTMLElement[] {
  if (!labelUsage.length) {
    return [el("h2", { text: "Labels" }), el("p", { className: "empty", text: EMPTY_LABELS })];
  }
  return [
    el("h2", { text: "Labels" }),
    usageTable({
      kind: "label", items: labelUsage, onView: (u, opener) => viewRows("label", u.Name, opener),
      actions: (u) => {
        const del = el("button", { type: "button", text: "Delete", "aria-label": `Delete label ${u.Name}` });
        const note = exportedNote(u.Exported);
        const body = [el("p", { text: deleteLabelText(u) }), ...(note ? [el("p", { className: "hint", text: note })] : [])];
        return { buttons: [del], rows: [confirmRow(`Delete label ${u.Name}`, del, body, () => doDeleteLabel(u.Name))] };
      },
    }),
  ];
}

async function doDeleteLabel(name: string) {
  if (!name.trim() || busy) return;
  busy = true;
  try {
    toast(deletedText(name, await app.RemoveLabel(name)));
  } catch (err) {
    toastError(err);
  }
  busy = false;
  await load();
  renderLabels();
}

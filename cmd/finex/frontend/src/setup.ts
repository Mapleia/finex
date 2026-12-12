// The setup screen: the user's category list, then label cleanup.
// Text from Go only ever goes in via textContent, never innerHTML.
import { categoryEdits, deleteLabelText, exportedNote, deletedText } from "./setup-state.ts";
import { confirmBox } from "./confirm.ts";
import { el } from "./dom.ts";
import { toast, toastError } from "./toast.ts";
import type { GoApp } from "./api.d.ts";
import type { LabelView } from "./models.d.ts";

type Step = "categories" | "labels";

const EMPTY_LABELS = "No labels yet. Labels you add on Categorize show here.";
const EMPTY_CATEGORIES = "No categories yet. Add the ones you use. The Categorize screen only offers these.";

let app: GoApp, root: HTMLElement;
let categories: string[] = [], labelUsage: LabelView[] = [];
let step: Step = "categories";
let deleting = false;

export function mount(section: HTMLElement, a: GoApp) {
  app = a;
  root = section;
}

export async function show() {
  try {
    [categories, labelUsage] = await Promise.all([app.Categories(), app.LabelUsage()]);
    categories ??= [];
    labelUsage ??= [];
  } catch (err) {
    toastError(err);
  }
  render();
}

function render() {
  const tab = (name: Step, text: string) => el("button", {
    type: "button", text, "aria-current": step === name ? "step" : "false",
    onclick: async () => {
      step = name;
      if (name === "labels") await loadLabels();
      render();
    },
  });
  root.replaceChildren(
    el("nav", { className: "steps", "aria-label": "Setup steps" }, tab("categories", "Categories"), tab("labels", "Labels")),
    step === "categories" ? categoriesStep() : labelsStep(),
  );
}

// One text field per category; the rows live in the DOM until Save. A loaded
// row keeps the name it was loaded with in data-was, so Save can send renames.
function categoryRow(name = ""): HTMLDivElement {
  const row: HTMLDivElement = el("div", { className: "category-row" },
    el("input", {
      type: "text", value: name, "aria-label": "Category name",
      onkeydown: (e) => {
        if ((e as KeyboardEvent).key !== "Enter") return;
        e.preventDefault();
        const next = categoryRow();
        row.after(next);
        next.querySelector("input")!.focus();
      },
    }),
    el("button", {
      type: "button", text: "×", "aria-label": name ? `Remove ${name}` : "Remove category",
      onclick: () => row.remove(),
    }));
  row.dataset.was = name;
  return row;
}

function categoriesStep() {
  const rows = el("div", { className: "category-rows" });
  const fill = (list: string[]) => rows.replaceChildren(...(list.length ? list : [""]).map(categoryRow));
  fill(categories);
  const status = el("p", { role: "status" });
  const hint = el("p");
  const setHint = () => {
    hint.className = categories.length ? "" : "empty";
    hint.textContent = categories.length ? "The Categorize screen only offers these." : EMPTY_CATEGORIES;
  };
  setHint();
  return el("div", { className: "categories" },
    el("h2", { text: "Categories" }),
    hint,
    rows,
    el("button", {
      type: "button", text: "+", className: "add-category", "aria-label": "Add category",
      onclick: () => {
        const row = categoryRow();
        rows.append(row);
        row.querySelector("input")!.focus();
      },
    }),
    el("div", { className: "buttons" }, el("button", {
      type: "button", className: "primary", text: "Save",
      onclick: async () => {
        try {
          const edits = [...rows.querySelectorAll<HTMLDivElement>(".category-row")]
            .map((r) => ({ Was: r.dataset.was ?? "", Name: r.querySelector("input")!.value }));
          const message = await app.SaveCategories(categoryEdits(edits));
          categories = (await app.Categories()) ?? [];
          fill(categories);
          setHint();
          status.className = "";
          status.textContent = message;
        } catch (err) {
          status.textContent = "";
          toastError(err);
        }
      },
    })),
    status,
  );
}

// loadLabels refreshes the usage table; a failure is toasted and the old table stays.
async function loadLabels() {
  try {
    labelUsage = await app.LabelUsage();
  } catch (err) {
    toastError(err);
  }
}

function labelsStep() {
  if (!labelUsage.length) {
    return el("div", { className: "labels" }, el("h2", { text: "Labels" }), el("p", { className: "empty", text: EMPTY_LABELS }));
  }
  const rows = labelUsage.flatMap((u) => {
    const del = el("button", { type: "button", text: "Delete", "aria-label": `Delete label ${u.Name}` });
    const row = el("tr", {},
      el("td", { text: u.Name }),
      el("td", { className: "num", text: String(u.Rows) }),
      el("td", { className: "num", text: String(u.Rules) }),
      el("td", { className: "num", text: String(u.Exported) }),
      el("td", { className: "actions" }, del));
    return [row, deleteConfirm(u, del)];
  });
  return el("div", { className: "labels" },
    el("h2", { text: "Labels" }),
    el("table", {},
      el("thead", {}, el("tr", {},
        el("th", { text: "Label" }), el("th", { className: "num", text: "Rows" }), el("th", { className: "num", text: "Rules" }),
        el("th", { className: "num", text: "In Spendee" }), el("th"))),
      el("tbody", {}, ...rows)));
}

// deleteConfirm is the confirm row under a label, shown by the Delete button.
function deleteConfirm(u: LabelView, opener: HTMLElement) {
  const note = exportedNote(u);
  const host = el("tr", { className: "label-confirm" });
  const confirm = confirmBox({
    label: `Delete label ${u.Name}`, opener, host, action: "Delete", onConfirm: () => doDelete(u.Name),
    body: [el("p", { text: deleteLabelText(u) }), ...(note ? [el("p", { className: "note", text: note })] : [])],
  });
  host.append(el("td", { colSpan: 5 }, confirm.box));
  opener.addEventListener("click", confirm.open);
  return host;
}

async function doDelete(name: string) {
  if (!name.trim() || deleting) return;
  deleting = true;
  try {
    toast(deletedText(name, await app.RemoveLabel(name)));
  } catch (err) {
    toastError(err);
  }
  deleting = false;
  await loadLabels();
  render();
}

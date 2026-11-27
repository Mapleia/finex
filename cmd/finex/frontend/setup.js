// The setup screen: accounts, then the user's category list.
// Text from Go only ever goes in via textContent, never innerHTML.
import {
  kindsFor, formatsFor, blankForm, formFromAccount, lockedFields, canRemove,
  cleanCategories, onboardingStep, fieldFor,
} from "./setup-state.js";
import { toast } from "./toast.js";

const EMPTY_CATEGORIES = "No categories yet. Add the ones you use. The Categorize screen only offers these.";

let app, root, options, accounts = [], categories = [];
let step = "accounts";
let form = blankForm();
let formError = "";
let confirmingRemove = "";

function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "text") e.textContent = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k in e) e[k] = v;
    else e.setAttribute(k, v);
  }
  e.append(...kids);
  return e;
}

function field(label, control, note) {
  return el("label", { className: "field" }, el("span", { text: label }), control, note ? el("small", { text: note }) : "");
}

function select(name, values, current, onchange, disabled = false) {
  const s = el("select", { name, disabled, onchange: (e) => onchange(e.target.value) },
    el("option", { value: "", text: "Choose…" }),
    ...values.map((v) => el("option", { value: v, text: v })));
  s.value = current;
  return s;
}

export function mount(section, a) {
  app = a;
  root = section;
  options = app.SetupOptions();
}

export async function show() {
  options = await options;
  try {
    [accounts, categories] = await Promise.all([app.Accounts(), app.Categories()]);
    accounts ??= [];
    categories ??= [];
    step = onboardingStep(accounts, categories);
    if (step === "done") step = "accounts";
    formError = "";
  } catch (err) {
    formError = String(err);
  }
  render();
}

function render() {
  const tab = (name, text) => el("button", {
    type: "button", text, "aria-current": step === name ? "step" : "false",
    onclick: () => { step = name; render(); },
  });
  root.replaceChildren(
    el("nav", { className: "steps", "aria-label": "Setup steps" }, tab("accounts", "1. Accounts"), tab("categories", "2. Categories")),
    step === "accounts" ? accountsStep() : categoriesStep(),
  );
}

function accountsStep() {
  const rows = accounts.map((a) => el("tr", {},
    el("td", { text: a.Wallet }), el("td", { text: a.Institution }), el("td", { text: a.Kind }),
    el("td", { text: a.Formats.join(", ") }), el("td", { text: a.Currency }), el("td", { text: a.Match }),
    el("td", { text: a.Start }),
    el("td", { className: "actions" },
      el("button", { type: "button", text: "Edit", onclick: () => { form = formFromAccount(a); formError = ""; render(); } }),
      removeButton(a)),
  ));
  const table = accounts.length
    ? el("table", {}, el("thead", {}, el("tr", {}, ...["Wallet", "Institution", "Kind", "Formats", "Currency", "Match", "Start", ""].map((h) => el("th", { text: h })))),
      el("tbody", {}, ...rows))
    : el("p", { className: "empty", text: "No accounts yet. Add the first one." });
  return el("div", { className: "accounts" }, table, accountForm());
}

function removeButton(a) {
  if (confirmingRemove === a.ID) {
    const msg = a.Statements
      ? `Remove ${a.Wallet}? Its ${a.Statements} ingested statement${a.Statements === 1 ? "" : "s"} and their rows will be deleted.`
      : `Remove ${a.Wallet}?`;
    return el("span", { className: "confirm" }, el("span", { text: msg }),
      el("button", { type: "button", text: "Remove", onclick: () => doRemove(a.ID) }),
      el("button", { type: "button", text: "Cancel", onclick: () => { confirmingRemove = ""; render(); } }));
  }
  return el("button", {
    type: "button", text: "Remove", disabled: !canRemove(a),
    title: canRemove(a) ? "" : "This account has been exported and can't be removed.",
    onclick: () => { confirmingRemove = a.ID; render(); },
  });
}

async function doRemove(id) {
  confirmingRemove = "";
  try {
    await app.RemoveAccount(id);
    accounts = (await app.Accounts()) ?? [];
    if (form.ID === id) form = blankForm();
    formError = "";
  } catch (err) {
    formError = String(err);
  }
  render();
}

function accountForm() {
  const locked = lockedFields(accounts.find((a) => a.ID === form.ID) ?? {});
  const kinds = kindsFor(options, form.Institution);
  const formats = formatsFor(options, form.Institution, form.Kind);
  const set = (key, value) => { form[key] = value; };
  const redraw = () => render();

  const checks = formats.map((f) => el("label", { className: "check" },
    el("input", {
      type: "checkbox", checked: form.Formats.includes(f.ParserID),
      onchange: (e) => {
        form.Formats = e.target.checked ? [...form.Formats, f.ParserID] : form.Formats.filter((x) => x !== f.ParserID);
      },
    }),
    ` ${f.Format}`));

  return el("form", {
    className: "account-form",
    onsubmit: async (e) => {
      e.preventDefault();
      try {
        await app.SaveAccount(form);
        accounts = (await app.Accounts()) ?? [];
        form = blankForm();
        formError = "";
        if (onboardingStep(accounts, categories) === "categories") step = "categories";
        render();
      } catch (err) {
        formError = "";
        render();
        focusField(fieldFor(String(err)));
        toast(String(err), { error: true });
      }
    },
  },
    el("h2", { text: form.ID ? "Edit account" : "Add account" }),
    field("Wallet (the Spendee wallet name)", el("input", { name: "Wallet", value: form.Wallet, required: true, oninput: (e) => set("Wallet", e.target.value) })),
    field("Institution", select("Institution", options.Institutions.map((i) => i.Name), form.Institution, (v) => { set("Institution", v); set("Kind", ""); set("Formats", []); redraw(); })),
    field("Kind", select("Kind", kinds, form.Kind, (v) => { set("Kind", v); set("Formats", []); redraw(); }, !form.Institution)),
    el("fieldset", { className: "formats", name: "Formats" }, el("legend", { text: "Statement formats" }),
      ...(checks.length ? checks : [el("small", { text: "Choose an institution and kind first." })])),
    field("Currency", select("Currency", options.Currencies, form.Currency, (v) => set("Currency", v), locked.includes("currency")),
      locked.includes("currency") ? "Fixed: this account has been exported." : ""),
    field("Match (optional)", el("input", { name: "Match", value: form.Match, oninput: (e) => set("Match", e.target.value) }),
      form.Institution === "Wise"
        ? "The balance ID: the number in the statement's file name, statement_<ID>_CAD_….csv. Blank: you pick the account for each file."
        : "The last digits of the card or account number. Blank: you pick the account for each file."),
    field("Start", el("input", { type: "date", name: "Start", value: form.Start, oninput: (e) => set("Start", e.target.value) }),
      "Only sets how far back the backfill guide looks. Rows dated earlier are still exported."),
    formError ? el("p", { className: "error", role: "alert", text: formError }) : "",
    el("div", { className: "buttons" },
      el("button", { type: "submit", className: "primary", text: form.ID ? "Save changes" : "Add account" }),
      form.ID ? el("button", { type: "button", text: "Cancel", onclick: () => { form = blankForm(); formError = ""; render(); } }) : ""),
  );
}

// focusField moves focus to the account-form field a save error is about:
// the first format box for Formats (Institution before one is chosen), and
// Wallet when the field is disabled.
function focusField(key) {
  const target = key === "Formats"
    ? root.querySelector(".formats input") ?? root.querySelector('.account-form [name="Institution"]')
    : root.querySelector(`.account-form [name="${key}"]`);
  (target && !target.disabled ? target : root.querySelector('.account-form [name="Wallet"]'))?.focus();
}

// One text field per category; the rows live in the DOM until Save.
function categoryRow(name = "") {
  const row = el("div", { className: "category-row" },
    el("input", {
      type: "text", value: name, "aria-label": "Category name",
      onkeydown: (e) => {
        if (e.key !== "Enter") return;
        e.preventDefault();
        const next = categoryRow();
        row.after(next);
        next.querySelector("input").focus();
      },
    }),
    el("button", {
      type: "button", text: "×", "aria-label": name ? `Remove ${name}` : "Remove category",
      onclick: () => row.remove(),
    }));
  return row;
}

function categoriesStep() {
  const rows = el("div", { className: "category-rows" });
  const fill = (list) => rows.replaceChildren(...(list.length ? list : [""]).map(categoryRow));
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
        row.querySelector("input").focus();
      },
    }),
    el("div", { className: "buttons" }, el("button", {
      type: "button", className: "primary", text: "Save",
      onclick: async () => {
        try {
          const names = [...rows.querySelectorAll("input")].map((i) => i.value);
          await app.SaveCategories(cleanCategories(names));
          categories = (await app.Categories()) ?? [];
          fill(categories);
          setHint();
          status.className = "";
          status.textContent = `Saved ${categories.length} categor${categories.length === 1 ? "y" : "ies"}.`;
        } catch (err) {
          status.textContent = "";
          const inputs = [...rows.querySelectorAll("input")];
          const named = String(err).match(/"([^"]+)"/)?.[1];
          (inputs.find((i) => named && i.value.trim() === named) ?? inputs.find((i) => !i.value.trim()) ?? inputs[0])?.focus();
          toast(String(err), { error: true });
        }
      },
    })),
    status,
  );
}

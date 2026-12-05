// The setup screen: accounts, the user's category list, then label cleanup.
// Text from Go only ever goes in via textContent, never innerHTML.
import {
  kindsFor, formatsFor, blankForm, formFromAccount, lockedFields, canRemove,
  categoryEdits, onboardingStep, deleteLabelText, exportedNote, deletedText, formFor, keepForm, MIRRORED,
} from "./setup-state.ts";
import { confirmBox } from "./confirm.ts";
import { needsNewWallet, upsertFile } from "./files-state.ts";
import { waitingStatement, type NewWallet } from "./waiting.ts";
import { count } from "./count.ts";
import { el } from "./dom.ts";
import { toast, toastError, errorText } from "./toast.ts";
import type { GoApp, On } from "./api.d.ts";
import type { AccountForm, AccountView, FileView, LabelView, SetupOptions } from "./models.d.ts";

type Step = "accounts" | "categories" | "labels" | "done";

const EMPTY_LABELS = "No labels yet. Labels you add on Categorize show here.";
const EMPTY_CATEGORIES = "No categories yet. Add the ones you use. The Categorize screen only offers these.";

let app: GoApp, root: HTMLElement, pending: Promise<SetupOptions>, options: SetupOptions;
let accounts: AccountView[] = [], categories: string[] = [], labelUsage: LabelView[] = [], files: FileView[] = [];
let newWallet: NewWallet;
let waitingBox: HTMLElement | undefined; // the accounts step's waiting list, repainted alone when a file arrives
let drafted = false; // editDraft ran: the next show opens the accounts step
let step: Step = "accounts";
let form = blankForm();
let formError = "";
let deleting = false;

function field(label: string, control: Node, note?: string) {
  return el("label", { className: "field" }, el("span", { text: label }), control, note ? el("small", { text: note }) : "");
}

function select(name: string, values: string[], current: string, onchange: (value: string) => void, disabled = false) {
  const s = el("select", { name, disabled, onchange: (e) => onchange((e.target as HTMLSelectElement).value) },
    el("option", { value: "", text: "Choose…" }),
    ...values.map((v) => el("option", { value: v, text: v })));
  s.value = current;
  return s;
}

export function mount(section: HTMLElement, a: GoApp, on: On, onNewWallet: NewWallet) {
  app = a;
  root = section;
  newWallet = onNewWallet;
  pending = app.SetupOptions();
  on("file:prepared", (view) => {
    files = upsertFile(files, view);
    paintWaiting();
  });
}

// editDraft loads f as a new account in the form. Setup opens on the accounts
// step the next time it is shown, so the draft is never hidden behind another step.
export function editDraft(f: AccountForm) {
  form = { ...f, Formats: [...f.Formats] };
  formError = "";
  drafted = true;
}

export async function show() {
  options = await pending;
  try {
    [accounts, categories, labelUsage, files] = await Promise.all([app.Accounts(), app.Categories(), app.LabelUsage(), app.PendingFiles()]);
    accounts ??= [];
    categories ??= [];
    labelUsage ??= [];
    files ??= [];
    form = keepForm(form, accounts);
    step = drafted ? "accounts" : onboardingStep(accounts, categories);
    if (step === "done") step = "accounts";
    formError = "";
  } catch (err) {
    formError = errorText(err);
  }
  drafted = false;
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
    el("nav", { className: "steps", "aria-label": "Setup steps" }, tab("accounts", "1. Accounts"), tab("categories", "2. Categories"), tab("labels", "3. Labels")),
    step === "accounts" ? accountsStep() : step === "categories" ? categoriesStep() : labelsStep(),
  );
}

function accountsStep() {
  const rows = accounts.map((a) => el("tr", {},
    el("td", { text: a.Wallet }), el("td", { text: a.Institution }), el("td", { text: a.Kind }),
    el("td", { text: a.Formats.join(", ") }), el("td", { text: a.Currency }), el("td", { text: a.Match }),
    el("td", { text: a.Start }),
    el("td", { className: "actions" },
      el("button", { type: "button", text: "Edit", onclick: () => { form = formFromAccount(a); formError = ""; render(); } }),
      ...removeButton(a)),
  ));
  const table = accounts.length
    ? el("table", {}, el("thead", {}, el("tr", {}, ...["Wallet", "Institution", "Kind", "Formats", "Currency", "Match", "Start", ""].map((h) => el("th", { text: h })))),
      el("tbody", {}, ...rows))
    : el("p", { className: "empty", text: "No accounts yet. Add the first one." });
  waitingBox = el("section", { className: "waiting-list", "aria-labelledby": "waiting-title" });
  paintWaiting();
  return el("div", { className: "accounts" }, table, waitingBox, accountForm());
}

// paintWaiting fills the waiting list: every statement no account fits, each
// with the New wallet button. It is empty of cards, with a hint, when none waits.
function paintWaiting() {
  if (!waitingBox) return;
  const items = files.flatMap((v) => v.Statements.filter((s) => needsNewWallet(v, s)).map((s) => {
    const what = [s.Account && `Account ${s.Account}`, s.From && `${s.From} to ${s.To}`].filter(Boolean).join(" · ");
    return el("li", {}, el("strong", { className: "name", text: v.Name }), el("span", { className: "hint", text: ` ${what}` }),
      waitingStatement(v, s, () => newWallet(v, s.Index)));
  }));
  waitingBox.replaceChildren(
    el("h2", { id: "waiting-title", text: "Statements waiting for an account" }),
    items.length ? el("ul", {}, ...items) : el("p", { className: "hint", text: "Drop a statement anywhere to add it here." }));
}

// removeButton is the Remove button and its hidden confirm; the confirm takes
// the button's place while open.
function removeButton(a: AccountView): HTMLElement[] {
  const open = el("button", {
    type: "button", text: "Remove", disabled: !canRemove(a),
    title: canRemove(a) ? "" : "This account has been exported and can't be removed.",
  });
  const msg = a.Statements
    ? `Remove ${a.Wallet}? Its ${count(a.Statements, "ingested statement", "ingested statements")} and their rows will be deleted.`
    : `Remove ${a.Wallet}?`;
  const confirm = confirmBox({
    label: `Remove ${a.Wallet}`, opener: open, hideOpener: true, action: "Remove",
    body: [el("p", { text: msg })], onConfirm: () => doRemove(a.ID),
  });
  open.addEventListener("click", confirm.open);
  return [open, confirm.box];
}

async function doRemove(id: string) {
  try {
    await app.RemoveAccount(id);
    accounts = await app.Accounts();
    if (form.ID === id) form = blankForm();
    formError = "";
  } catch (err) {
    formError = errorText(err);
  }
  render();
}

function accountForm() {
  const current = accounts.find((a) => a.ID === form.ID);
  const locked = lockedFields(current ?? {});
  const kinds = kindsFor(options, form.Institution);
  const formats = formatsFor(options, form.Institution, form.Kind);
  const mirrored = form.Kind === MIRRORED;
  const set = <F extends keyof AccountForm>(key: F, value: AccountForm[F]) => { form[key] = value; };
  const redraw = () => render();

  const checks = formats.map((f) => el("label", { className: "check" },
    el("input", {
      type: "checkbox", checked: form.Formats.includes(f.ParserID),
      onchange: (e) => {
        form.Formats = (e.target as HTMLInputElement).checked ? [...form.Formats, f.ParserID] : form.Formats.filter((x) => x !== f.ParserID);
      },
    }),
    ` ${f.Format}`));

  return el("form", {
    className: "account-form",
    onsubmit: async (e: SubmitEvent) => {
      e.preventDefault();
      try {
        await app.SaveAccount(form);
      } catch (err) {
        formError = "";
        render();
        toastError(err);
        return;
      }
      try {
        [accounts, files] = await Promise.all([app.Accounts(), app.PendingFiles()]); // a waiting file may now have its account
      } catch (err) {
        toastError(err); // the account is saved; the lists stay as they were
      }
      form = blankForm();
      formError = "";
      if (onboardingStep(accounts, categories) === "categories") step = "categories";
      render();
    },
  },
    el("h2", { text: form.ID ? "Edit account" : "Add account" }),
    field("Wallet (the Spendee wallet name)", el("input", { name: "Wallet", value: form.Wallet, required: true, oninput: (e) => set("Wallet", (e.target as HTMLInputElement).value) })),
    el("label", { className: "check" },
      el("input", {
        type: "checkbox", name: "Mirrored", checked: mirrored,
        onchange: (e) => { form = formFor(options, form, (e.target as HTMLInputElement).checked ? MIRRORED : ""); redraw(); },
      }),
      " No statements (mirrored)"),
    ...(mirrored ? [
      el("small", { className: "hint", text: "Its rows come from transfers you send to it on the Transfers screen." }),
      field("Institution", el("input", { name: "Institution", value: form.Institution, oninput: (e) => set("Institution", (e.target as HTMLInputElement).value) })),
    ] : [
      field("Institution", select("Institution", options.Institutions.map((i) => i.Name), form.Institution, (v) => { set("Institution", v); set("Kind", ""); set("Formats", []); redraw(); })),
      field("Kind", select("Kind", kinds, form.Kind, (v) => { form = formFor(options, form, v); redraw(); }, !form.Institution)),
      el("fieldset", { className: "formats", name: "Formats" }, el("legend", { text: "Statement formats" }),
        ...(checks.length ? checks : [el("small", { text: "Choose an institution and kind first." })])),
    ]),
    field("Currency", select("Currency", options.Currencies, form.Currency, (v) => set("Currency", v), locked.includes("currency")),
      current?.CurrencyLock ?? ""),
    ...(mirrored ? [] : [
      field("Match (optional)", el("input", { name: "Match", value: form.Match, oninput: (e) => set("Match", (e.target as HTMLInputElement).value) }),
        form.Institution === "Wise"
          ? "Balance IDs: the number in each statement's file name, statement_<ID>_CAD_….csv. Separate several with commas. Blank: you pick the account for each file."
          : "The last digits of the card or account number. Separate several with commas, e.g. a replaced card. Blank: you pick the account for each file.")
    ]),
    field("Start", el("input", { type: "date", name: "Start", value: form.Start, oninput: (e) => set("Start", (e.target as HTMLInputElement).value) }),
      "Only sets how far back the backfill guide looks. Rows dated earlier are still exported."),
    formError ? el("p", { className: "error", role: "alert", text: formError }) : "",
    el("div", { className: "buttons" },
      el("button", { type: "submit", className: "primary", text: form.ID ? "Save changes" : "Add account" }),
      form.ID ? el("button", { type: "button", text: "Cancel", onclick: () => { form = blankForm(); formError = ""; render(); } }) : ""),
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

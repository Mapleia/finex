// The account form and the Remove button with its confirm, used by the wallets
// screen. Text from Go only ever goes in via textContent, never innerHTML.
import { kindsFor, formatsFor, lockedFields, canRemove, formFor, MIRRORED } from "./accounts-state.ts";
import { confirmBox } from "./confirm.ts";
import { count } from "./count.ts";
import { el } from "./dom.ts";
import { toastError } from "./toast.ts";
import type { GoApp } from "./api.d.ts";
import type { AccountForm, AccountView, SetupOptions } from "./models.d.ts";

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

/** What accountForm needs: the form's first values, and the saved account when editing one. */
export interface AccountFormOptions {
  app: GoApp;
  options: SetupOptions;
  draft: AccountForm;
  current?: AccountView;
  /** onSaved runs after Go saved the account. */
  onSaved: () => void;
  onCancel: () => void;
}

/** accountForm is the add or edit form for o.draft; it keeps its own copy of the values. */
export function accountForm(o: AccountFormOptions): HTMLFormElement {
  let form: AccountForm = { ...o.draft, Formats: [...o.draft.Formats] };
  const locked = lockedFields(o.current ?? {});
  const set = <F extends keyof AccountForm>(key: F, value: AccountForm[F]) => { form[key] = value; };
  const root = el("form", {
    className: "account-form",
    onsubmit: async (e: SubmitEvent) => {
      e.preventDefault();
      try {
        await o.app.SaveAccount(form);
      } catch (err) {
        toastError(err);
        return;
      }
      o.onSaved();
    },
  });

  const draw = () => {
    const kinds = kindsFor(o.options, form.Institution);
    const formats = formatsFor(o.options, form.Institution, form.Kind);
    const mirrored = form.Kind === MIRRORED;
    const checks = formats.map((f) => el("label", { className: "check" },
      el("input", {
        type: "checkbox", checked: form.Formats.includes(f.ParserID),
        onchange: (e) => {
          form.Formats = (e.target as HTMLInputElement).checked ? [...form.Formats, f.ParserID] : form.Formats.filter((x) => x !== f.ParserID);
        },
      }),
      ` ${f.Format}`));
    root.replaceChildren(
      el("h2", { text: form.ID ? "Edit wallet" : "Add wallet" }),
      field("Wallet (the Spendee wallet name)", el("input", { name: "Wallet", value: form.Wallet, required: true, oninput: (e) => set("Wallet", (e.target as HTMLInputElement).value) })),
      el("label", { className: "check" },
        el("input", {
          type: "checkbox", name: "Mirrored", checked: mirrored,
          onchange: (e) => { form = formFor(o.options, form, (e.target as HTMLInputElement).checked ? MIRRORED : ""); draw(); },
        }),
        " No statements (mirrored)"),
      ...(mirrored ? [
        el("small", { className: "hint", text: "Its rows come from transfers you send to it on the Transfers screen." }),
        field("Institution", el("input", { name: "Institution", value: form.Institution, oninput: (e) => set("Institution", (e.target as HTMLInputElement).value) })),
      ] : [
        field("Institution", select("Institution", o.options.Institutions.map((i) => i.Name), form.Institution, (v) => { set("Institution", v); set("Kind", ""); set("Formats", []); draw(); })),
        field("Kind", select("Kind", kinds, form.Kind, (v) => { form = formFor(o.options, form, v); draw(); }, !form.Institution)),
        el("fieldset", { className: "formats", name: "Formats" }, el("legend", { text: "Statement formats" }),
          ...(checks.length ? checks : [el("small", { text: "Choose an institution and kind first." })])),
      ]),
      field("Currency", select("Currency", o.options.Currencies, form.Currency, (v) => set("Currency", v), locked.includes("currency")),
        o.current?.CurrencyLock ?? ""),
      ...(mirrored ? [] : [
        field("Match (optional)", el("input", { name: "Match", value: form.Match, oninput: (e) => set("Match", (e.target as HTMLInputElement).value) }),
          form.Institution === "Wise"
            ? "Balance IDs: the number in each statement's file name, statement_<ID>_CAD_….csv. Separate several with commas. Blank: you pick the account for each file."
            : "The last digits of the card or account number. Separate several with commas, e.g. a replaced card. Blank: you pick the account for each file."),
      ]),
      field("Start", el("input", { type: "date", name: "Start", value: form.Start, oninput: (e) => set("Start", (e.target as HTMLInputElement).value) }),
        "Only sets how far back the backfill guide looks. Rows dated earlier are still exported."),
      el("div", { className: "buttons" },
        el("button", { type: "submit", className: "primary", text: form.ID ? "Save changes" : "Add wallet" }),
        el("button", { type: "button", text: "Cancel", onclick: o.onCancel })),
    );
  };
  draw();
  return root;
}

/**
 * removeButton is the Remove button and its hidden confirm; the confirm takes
 * the button's place while open. onRemoved runs once Go has removed the account.
 */
export function removeButton(app: GoApp, a: AccountView, onRemoved: () => void): HTMLElement[] {
  const open = el("button", {
    type: "button", text: "Remove wallet", disabled: !canRemove(a),
    title: canRemove(a) ? "" : "This wallet has been exported and can't be removed.",
  });
  const msg = a.Statements
    ? `Remove ${a.Wallet}? Its ${count(a.Statements, "ingested statement", "ingested statements")} and their rows will be deleted.`
    : `Remove ${a.Wallet}?`;
  const confirm = confirmBox({
    label: `Remove ${a.Wallet}`, opener: open, hideOpener: true, action: "Remove",
    body: [el("p", { text: msg })],
    onConfirm: async () => {
      try {
        await app.RemoveAccount(a.ID);
      } catch (err) {
        toastError(err);
        return;
      }
      onRemoved();
    },
  });
  open.addEventListener("click", confirm.open);
  return [open, confirm.box];
}

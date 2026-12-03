// Setup screen logic with no DOM and no Go calls.
import { count } from "./count.ts";
import type { AccountForm, AccountView, CategoryEdit, FormatChoice, LabelChange, LabelView, SetupOptions } from "./models.d.ts";

/** The step onboarding opens on. */
export type OnboardingStep = "accounts" | "categories" | "done";

/** Kinds the institution has formats for. */
export function kindsFor(options: SetupOptions, institution: string): string[] {
  const inst = (options?.Institutions ?? []).find((i) => i.Name === institution);
  return inst ? inst.Kinds.map((k) => k.Kind) : [];
}

/** Format choices for an institution and kind. */
export function formatsFor(options: SetupOptions, institution: string, kind: string): FormatChoice[] {
  const inst = (options?.Institutions ?? []).find((i) => i.Name === institution);
  return inst?.Kinds.find((k) => k.Kind === kind)?.Formats ?? [];
}

/** The kind of an account with no statements; its rows come from Transfers. */
export const MIRRORED = "mirrored";

/**
 * The form after choosing a kind. Formats always reset. A mirrored form also clears Match and
 * keeps Institution as free text; any other kind keeps Institution only when it is a supported one.
 */
export function formFor(options: SetupOptions, form: AccountForm, kind: string): AccountForm {
  const supported = (options?.Institutions ?? []).some((i) => i.Name === form.Institution);
  if (kind === MIRRORED) return { ...form, Kind: kind, Formats: [], Match: "" };
  return { ...form, Kind: kind, Formats: [], Institution: supported ? form.Institution : "" };
}

/** An empty form for a new account. */
export function blankForm(): AccountForm {
  return { ID: "", Institution: "", Kind: "", Formats: [], Currency: "", Wallet: "", Match: "", Start: "" };
}

/**
 * keepForm is form when it is for a new account or for an account that still
 * exists, else a blank form: Start over can delete the account being edited.
 */
export function keepForm(form: AccountForm, accounts: { ID: string }[]): AccountForm {
  return !form.ID || accounts.some((a) => a.ID === form.ID) ? form : blankForm();
}

/** The editable fields of an AccountView. */
export function formFromAccount(view: AccountView): AccountForm {
  const { ID, Institution, Kind, Formats, Currency, Wallet, Match, Start } = view;
  return { ID, Institution, Kind, Formats: [...Formats], Currency, Wallet, Match, Start };
}

/** Fields the form must not let the user change: Currency when Go gives a CurrencyLock reason. */
export function lockedFields(view: { CurrencyLock?: string }): string[] {
  return view.CurrencyLock ? ["currency"] : [];
}

export function canRemove(view: AccountView): boolean {
  return !view.Exported;
}

/**
 * The category rows as SaveCategories takes them, names trimmed. Every loaded
 * row is sent, even blank, so Go can refuse it; a new row is dropped when
 * blank or when another row already has its name.
 */
export function categoryEdits(rows: CategoryEdit[]): CategoryEdit[] {
  const trimmed = rows.map((r) => ({ Was: r.Was, Name: r.Name.trim() }));
  const taken = new Set(trimmed.filter((r) => r.Was).map((r) => r.Name));
  return trimmed.filter((r) => {
    if (r.Was) return true;
    if (!r.Name || taken.has(r.Name)) return false;
    taken.add(r.Name);
    return true;
  });
}

/** Which onboarding step to open on: "accounts", "categories" or "done". */
export function onboardingStep(accounts: AccountView[], categories: string[]): OnboardingStep {
  if (!accounts?.length) return "accounts";
  return categories?.length ? "done" : "categories";
}

/** The delete confirmation's question for a LabelUsage row. */
export function deleteLabelText(u: LabelView): string {
  return `Delete '${u.Name}' from ${count(u.Rows, "row", "rows")} and ${count(u.Rules, "rule", "rules")}?`;
}

/** The note shown when some of the label's rows are already in Spendee; "" when none. */
export function exportedNote(u: LabelView): string {
  return spendeeNote(u.Exported, "are");
}

// spendeeNote reminds the user to change rows already exported in Spendee too.
function spendeeNote(n: number, verb: string): string {
  if (!n) return "";
  return `${count(n, "row", "rows")} ${n === 1 ? verb.replace("are", "is") : verb} already in Spendee; change the label there too.`;
}

/** The toast after RemoveLabel, from its {Rows, InSpendee, Rules, RulesDeleted} result. */
export function deletedText(name: string, r: LabelChange): string {
  const rules = (r.Rules ?? 0) + (r.RulesDeleted ?? 0);
  const parts = [`Deleted '${name}' from ${count(r.Rows, "row", "rows")} and ${count(rules, "rule", "rules")}.`];
  if (r.RulesDeleted) parts.push(`${count(r.RulesDeleted, "rule", "rules")} had nothing left and ${r.RulesDeleted === 1 ? "was" : "were"} deleted.`);
  const note = spendeeNote(r.InSpendee, "are");
  if (note) parts.push(`Of those rows, ${note.charAt(0).toLowerCase()}${note.slice(1)}`);
  return parts.join(" ");
}

// Account form logic with no DOM and no Go calls.
import type { AccountForm, AccountView, FormatChoice, SetupOptions } from "./models.d.ts";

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

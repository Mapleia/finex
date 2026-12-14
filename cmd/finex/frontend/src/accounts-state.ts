// Account form logic with no DOM and no Go calls.
import type { AccountForm, AccountView, FormatChoice, SetupOptions } from "./models.d.ts";

const institution = (options: SetupOptions, name: string) => options.Institutions.find((i) => i.Name === name);

/** Kinds the institution has formats for. */
export function kindsFor(options: SetupOptions, name: string): string[] {
  return institution(options, name)?.Kinds.map((k) => k.Kind) ?? [];
}

/** Format choices for an institution and kind. */
export function formatsFor(options: SetupOptions, name: string, kind: string): FormatChoice[] {
  return institution(options, name)?.Kinds.find((k) => k.Kind === kind)?.Formats ?? [];
}

/** The kind of an account with no statements; its rows come from Transfers. */
export const MIRRORED = "mirrored";

/**
 * The form after choosing a kind. Formats always reset. A mirrored form also clears Match and
 * keeps Institution as free text; any other kind keeps Institution only when it is a supported one.
 */
export function formFor(options: SetupOptions, form: AccountForm, kind: string): AccountForm {
  const supported = institution(options, form.Institution) !== undefined;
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

// Pure logic for the setup screen: no DOM, no calls into Go.

/** Kinds the institution has formats for. */
export function kindsFor(options, institution) {
  const inst = (options?.Institutions ?? []).find((i) => i.Name === institution);
  return (inst?.Kinds ?? []).map((k) => k.Kind);
}

/** Format choices for an institution and kind. */
export function formatsFor(options, institution, kind) {
  const inst = (options?.Institutions ?? []).find((i) => i.Name === institution);
  return inst?.Kinds.find((k) => k.Kind === kind)?.Formats ?? [];
}

/** An empty form for a new account. */
export function blankForm() {
  return { ID: "", Institution: "", Kind: "", Formats: [], Currency: "", Wallet: "", Match: "", Start: "" };
}

/** The editable fields of an AccountView. */
export function formFromAccount(view) {
  const { ID, Institution, Kind, Formats, Currency, Wallet, Match, Start } = view;
  return { ID, Institution, Kind, Formats: [...Formats], Currency, Wallet, Match, Start };
}

/** Fields the form must not let the user change. */
export function lockedFields(view) {
  return view.Exported ? ["currency"] : [];
}

export function canRemove(view) {
  return !view.Exported;
}

/** One category per line, trimmed; blank lines and repeats dropped. */
export function categoriesFromText(text) {
  const out = [];
  for (const line of text.split("\n")) {
    const name = line.trim();
    if (name && !out.includes(name)) out.push(name);
  }
  return out;
}

export function categoriesToText(list) {
  return (list ?? []).join("\n");
}

/** Which onboarding step to open on: "accounts", "categories" or "done". */
export function onboardingStep(accounts, categories) {
  if (!accounts?.length) return "accounts";
  return categories?.length ? "done" : "categories";
}

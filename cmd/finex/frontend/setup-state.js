// Setup screen logic with no DOM and no Go calls.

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

/** Category names trimmed; blanks and repeats dropped, first wins. */
export function cleanCategories(names) {
  const out = [];
  for (const raw of names ?? []) {
    const name = raw.trim();
    if (name && !out.includes(name)) out.push(name);
  }
  return out;
}

/** Which onboarding step to open on: "accounts", "categories" or "done". */
export function onboardingStep(accounts, categories) {
  if (!accounts?.length) return "accounts";
  return categories?.length ? "done" : "categories";
}

const FIELDS = ["Wallet", "Institution", "Kind", "Formats", "Currency", "Match", "Start"];

// fieldFor names the account-form field a save error is about: the one it
// mentions first, or Wallet when it names none.
export function fieldFor(message) {
  const text = message.toLowerCase();
  let best = "Wallet", at = Infinity;
  for (const f of FIELDS) {
    const i = text.indexOf(f.toLowerCase());
    if (i >= 0 && i < at) [best, at] = [f, i];
  }
  return best;
}

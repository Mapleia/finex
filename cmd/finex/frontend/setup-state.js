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


const count = (n, one, many) => `${n} ${n === 1 ? one : many}`;

/** The delete confirmation's question for a LabelUsage row. */
export function deleteLabelText(u) {
  return `Delete '${u.Name}' from ${count(u.Rows, "row", "rows")} and ${count(u.Rules, "rule", "rules")}?`;
}

/** The note shown when some of the label's rows are already in Spendee; "" when none. */
export function exportedNote(u) {
  if (!u.Exported) return "";
  return u.Exported === 1
    ? "1 row is already in Spendee and keeps it; change that in Spendee."
    : `${u.Exported} rows are already in Spendee and keep it; change those in Spendee.`;
}

/** The toast after RemoveLabel, from its {Rows, Rules, SkippedExported} result. */
export function deletedText(name, r) {
  const text = `Deleted '${name}' from ${count(r.Rows, "row", "rows")} and ${count(r.Rules, "rule", "rules")}.`;
  if (!r.SkippedExported) return text;
  const n = r.SkippedExported;
  return `${text} ${n === 1 ? "1 row" : `${n} rows`} already in Spendee ${n === 1 ? "keeps" : "keep"} it.`;
}

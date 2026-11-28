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

const count = (n, one, many) => `${n} ${n === 1 ? one : many}`;

/** The delete confirmation's question for a LabelUsage row. */
export function deleteLabelText(u) {
  return `Delete '${u.Name}' from ${count(u.Rows, "row", "rows")} and ${count(u.Rules, "rule", "rules")}?`;
}

/** The note shown when some of the label's rows are already in Spendee; "" when none. */
export function exportedNote(u) {
  return spendeeNote(u.Exported, "are");
}

// spendeeNote reminds the user to change rows already exported in Spendee too.
function spendeeNote(n, verb) {
  if (!n) return "";
  const rows = n === 1 ? "1 row" : `${n} rows`;
  return `${rows} ${n === 1 ? verb.replace("are", "is") : verb} already in Spendee; change the label there too.`;
}

/** The toast after RemoveLabel, from its {Rows, InSpendee, Rules, RulesDeleted} result. */
export function deletedText(name, r) {
  const rules = (r.Rules ?? 0) + (r.RulesDeleted ?? 0);
  const parts = [`Deleted '${name}' from ${count(r.Rows, "row", "rows")} and ${count(rules, "rule", "rules")}.`];
  if (r.RulesDeleted) parts.push(`${count(r.RulesDeleted, "rule", "rules")} had nothing left and ${r.RulesDeleted === 1 ? "was" : "were"} deleted.`);
  const note = spendeeNote(r.InSpendee, "are");
  if (note) parts.push(`Of those rows, ${note.charAt(0).toLowerCase()}${note.slice(1)}`);
  return parts.join(" ");
}

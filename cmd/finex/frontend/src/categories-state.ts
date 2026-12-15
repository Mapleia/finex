// Categories and Labels logic with no DOM and no Go calls.
import { count } from "./count.ts";
import type { CategoryEdit, LabelChange, LabelView } from "./models.d.ts";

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

/** The delete confirmation's question for a LabelUsage row. */
export function deleteLabelText(u: LabelView): string {
  return `Delete '${u.Name}' from ${count(u.Rows, "row", "rows")} and ${count(u.Rules, "rule", "rules")}?`;
}

/** The note shown when n of the label's rows are already exported; "" when none. */
export const exportedNote = (n: number): string =>
  n ? `${count(n, "row", "rows")} ${n === 1 ? "is" : "are"} already exported; change the label in the app too.` : "";

/** The toast after RemoveLabel, from its {Rows, Exported, Rules, RulesDeleted} result. */
export function deletedText(name: string, r: LabelChange): string {
  const rules = r.Rules + r.RulesDeleted;
  const parts = [`Deleted '${name}' from ${count(r.Rows, "row", "rows")} and ${count(rules, "rule", "rules")}.`];
  if (r.RulesDeleted) parts.push(`${count(r.RulesDeleted, "rule", "rules")} had nothing left and ${r.RulesDeleted === 1 ? "was" : "were"} deleted.`);
  const note = exportedNote(r.Exported);
  if (note) parts.push(`Of those rows, ${note.charAt(0).toLowerCase()}${note.slice(1)}`);
  return parts.join(" ");
}

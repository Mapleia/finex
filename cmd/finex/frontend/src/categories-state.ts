// Categories and Labels logic with no DOM and no Go calls.
import { count } from "./count.ts";
import type { CategoryEdit, LabelChange, UsageView } from "./models.d.ts";

/** The built-in category pairing gives transfers; Go refuses to rename or remove it. */
export const TRANSFER = "Transfer";

// keepAll is every category as an unchanged SaveCategories entry.
const keepAll = (list: string[]): CategoryEdit[] => list.map((n) => ({ Was: n, Name: n }));

/** The whole list as SaveCategories takes it, with `was` renamed to `name` (trimmed). */
export const renameEdits = (list: string[], was: string, name: string): CategoryEdit[] =>
  keepAll(list).map((e) => (e.Was === was ? { Was: was, Name: name.trim() } : e));

/** The whole list without `name`: a loaded category left out is removed. */
export const deleteEdits = (list: string[], name: string): CategoryEdit[] => keepAll(list.filter((n) => n !== name));

/** The whole list plus a new category, trimmed. A blank or repeated name goes to Go, which refuses it. */
export const addEdits = (list: string[], name: string): CategoryEdit[] => [...keepAll(list), { Was: "", Name: name.trim() }];

/** The delete confirmation's effect for a CategoryUsage row; rows already exported keep their category. */
export function deleteCategoryText(u: UsageView): string {
  const rows = u.Rows - u.Exported, one = rows === 1;
  return `${count(rows, "row", "rows")} ${one ? "becomes" : "become"} uncategorized and ${count(u.Rules, "rule", "rules")} ${u.Rules === 1 ? "is" : "are"} deleted. Rows already exported keep their category.`;
}

/** The delete confirmation's question for a LabelUsage row. */
export function deleteLabelText(u: UsageView): string {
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

// Pure logic for the categorize screen.
import { count } from "./count.ts";
import type { MatchView, RuleView, SuggestionView } from "./models.d.ts";

/** What committing typed text as a label does; see resolveLabel. */
export type LabelPick =
  | { kind: "skip" }
  | { kind: "add"; label: string }
  | { kind: "ask"; label: string; suggest: string };

/** A paired row's category belongs to its pair, so it can't be ticked; Go refuses it too. */
export const tickable = (m: Pick<MatchView, "Paired">): boolean => !m.Paired;

/** The IDs of the uncategorized, unpaired matches: those start ticked. */
export function initialSelection(matches: MatchView[]): Set<number> {
  return new Set(matches.filter((m) => m.Category === "" && tickable(m)).map((m) => m.ID));
}

/** The matches to show; categorized ones are hidden when onlyUncategorized is on. */
export function visible(matches: MatchView[], onlyUncategorized: boolean): MatchView[] {
  return matches.filter((m) => !onlyUncategorized || m.Category === "");
}

export function counts(matches: MatchView[]): { total: number; uncategorized: number; categorized: number } {
  const total = matches.length;
  const uncategorized = matches.filter((m) => m.Category === "").length;
  return { total, uncategorized, categorized: total - uncategorized };
}

/** Ticks every visible tickable match in selection, or unticks every visible one. */
export function toggleAll(selection: Set<number>, visibleMatches: MatchView[], on: boolean): void {
  for (const m of visibleMatches) {
    if (on && tickable(m)) selection.add(m.ID);
    else if (!on) selection.delete(m.ID);
  }
}

/** The visible tickable matches that are ticked. Hidden ticked rows don't count. */
export function selectedVisible(selection: Set<number>, visibleMatches: MatchView[]): MatchView[] {
  return visibleMatches.filter((m) => selection.has(m.ID) && tickable(m));
}

/** The Apply button's text, e.g. Apply "Groceries" to 16 selected. */
export function applyButtonText(category: string, labels: string[], n: number): string {
  const parts: string[] = [];
  if (category) parts.push(`"${category}"`);
  if (labels.length) parts.push(`${category ? "and labels" : "labels"} "${labels.join(", ")}"`);
  return ["Apply", ...parts, "to", n, "selected"].join(" ");
}

/** Whether Apply can run: something to add and at least one row. */
export function canApply(category: string, labels: string[], n: number): boolean {
  return n > 0 && (category !== "" || labels.length > 0);
}

/** The line an empty matches table shows. total counts matches before the filter. */
export function emptyMatchesText(similar: string, total: number): string {
  if (!similar.trim()) return "Pick a row from the queue, or type in Description.";
  if (total === 0) return "No rows match.";
  return "Every match already has a category. Untick only uncategorized to see them.";
}

const lower = (s: string) => s.trim().toLocaleLowerCase();

// oneEdit says whether a and b differ by exactly one insert, delete or substitution.
function oneEdit(a: string, b: string): boolean {
  if (Math.abs(a.length - b.length) > 1 || a === b) return false;
  const [s, l] = a.length <= b.length ? [a, b] : [b, a];
  let i = 0;
  while (i < s.length && s[i] === l[i]) i++;
  return s.length === l.length ? s.slice(i + 1) === l.slice(i + 1) : s.slice(i) === l.slice(i + 1);
}

/** Whether two labels look like one: a plural "s" apart, or one typo apart at 4+ letters. Equal is not near. */
export function isNear(a: string, b: string): boolean {
  const x = lower(a), y = lower(b);
  if (!x || !y || x === y) return false;
  if (x + "s" === y || y + "s" === x) return true;
  return Math.min(x.length, y.length) >= 4 && oneEdit(x, y);
}

/** Known labels for typed text, minus chosen ones: prefix matches, then contains, then near-duplicates. */
export function rankSuggestions(text: string, known: string[], chosen: string[]): string[] {
  const t = lower(text);
  if (!t) return [];
  const pool = known.filter((k) => !chosen.some((c) => lower(c) === lower(k)));
  const prefix = pool.filter((k) => lower(k).startsWith(t));
  const contains = pool.filter((k) => !lower(k).startsWith(t) && lower(k).includes(t));
  const near = pool.filter((k) => !lower(k).includes(t) && isNear(t, k));
  return [...prefix, ...contains, ...near];
}

/** options with the recently used ones first, newest first (ignoring case); the rest keep their order. */
export function byRecent(options: string[], recent: string[]): string[] {
  const rank = (o: string) => {
    const i = recent.findIndex((r) => lower(r) === lower(o));
    return i < 0 ? recent.length : i;
  };
  return [...options].sort((a, b) => rank(a) - rank(b)); // stable, so ties keep their order
}

/**
 * A field's suggestions: blank lists every option not already chosen, else
 * rankSuggestions' groups. Recently used options lead, within each group.
 */
export function suggest(text: string, known: string[], chosen: string[], recent: string[]): string[] {
  const ordered = byRecent(known, recent);
  if (text.trim()) return rankSuggestions(text, ordered, chosen);
  return ordered.filter((k) => !chosen.some((c) => lower(c) === lower(k)));
}

/** recent after values were used: each moved to the front once (ignoring case), blanks skipped, at most max kept. */
export function used(recent: string[], values: string[], max: number): string[] {
  const front: string[] = [];
  for (const v of values.map((x) => x.trim())) {
    if (v && !front.some((f) => lower(f) === lower(v))) front.push(v);
  }
  return [...front, ...recent.filter((r) => !front.some((f) => lower(f) === lower(r)))].slice(0, max);
}

/**
 * What committing typed text as a label does: skip (blank or already a chip),
 * add (with an existing label's spelling when equal ignoring case), or ask
 * when it is a near-duplicate of a known label.
 */
export function resolveLabel(text: string, known: string[], chips: string[]): LabelPick {
  const t = text.trim();
  if (!t || chips.some((c) => lower(c) === lower(t))) return { kind: "skip" };
  const same = known.find((k) => lower(k) === lower(t));
  if (same) return { kind: "add", label: same };
  const near = known.find((k) => isNear(t, k));
  if (near) return { kind: "ask", label: t, suggest: near };
  return { kind: "add", label: t };
}

/** The queue split by wallet, wallets in order of first appearance, rows in queue order. */
export function groupByWallet<T extends { Wallet: string }>(queue: T[]): { wallet: string; rows: T[] }[] {
  const groups = new Map<string, T[]>();
  for (const m of queue) groups.set(m.Wallet, [...(groups.get(m.Wallet) ?? []), m]);
  return [...groups].map(([wallet, rows]) => ({ wallet, rows }));
}

/**
 * The amount condition to search with while the amounts are still being typed:
 * none until there is an amount (or, for "<", above 0), and "between" counts
 * from the first amount until the second is typed and not below it. Apply
 * sends the fields as they are, so Go refuses an unfinished condition there.
 */
export function typingOp(op: string, amount: string, to: string): string {
  if (!amount.trim() || (op === "<" && Number(amount) <= 0)) return "";
  return op === "between" && (!to.trim() || Number(to) < Number(amount)) ? ">=" : op;
}

/** A suggestion's line: the rule, the evidence, and the exceptions that rules keep. */
export function suggestionLine(s: SuggestionView): string {
  const parts = [`"${s.Pattern}" → ${s.Category}`, `${count(s.Agree, "row", "rows")} ${s.Agree === 1 ? "agrees" : "agree"}`];
  if (s.Catch > 0) parts.push(`would also catch ${s.Catch} uncategorized`);
  if (s.Kept.length) {
    const rows = s.Kept.reduce((n, k) => n + k.Rows, 0);
    parts.push(`${count(rows, "exception", "exceptions")} kept by ${s.Kept.length === 1 ? "rule" : "rules"} ${s.Kept.map((k) => `"${k.Rule}"`).join(", ")}`);
  }
  return parts.join(" · ");
}

/** splitSuggestions puts first the suggestions that would catch an uncategorized row; the rest wait behind "Show more". */
export function splitSuggestions<T extends Pick<SuggestionView, "Catch">>(list: T[]): { catching: T[]; more: T[] } {
  return { catching: list.filter((s) => s.Catch > 0), more: list.filter((s) => s.Catch === 0) };
}

/** What the new rule makes redundant, for the offer to remove the older rules. */
export function redundantText(pattern: string, rules: Pick<RuleView, "Pattern">[]): string {
  return `${pattern} now covers ${count(rules.length, "rule", "rules")} with the same category: ${rules.map((r) => r.Pattern).join(", ")}`;
}

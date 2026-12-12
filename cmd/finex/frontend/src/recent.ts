// The categories and labels the user applied lately, newest first, kept in
// the WebView's localStorage. It only orders suggestions, so a missing or
// unreadable store just means no recency.
import { used } from "./categorize-state.ts";

export type RecentKind = "category" | "labels";

const key = (kind: RecentKind) => `finex.recent.${kind}`;

/** recent is the stored list for kind, newest first. */
export function recent(kind: RecentKind): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(key(kind)) ?? "[]");
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

/** remember moves values to the front of kind's list, keeping the 50 newest. */
export function remember(kind: RecentKind, values: string[]) {
  try {
    localStorage.setItem(key(kind), JSON.stringify(used(recent(kind), values, 50)));
  } catch {
    // storage unavailable: suggestions keep their plain order
  }
}

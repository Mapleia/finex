// Pure logic for the categorize screen. Go sends null for an empty list.

/** The IDs of the uncategorized matches: those start ticked. */
export function initialSelection(matches) {
  return new Set((matches ?? []).filter((m) => m.Category === "").map((m) => m.ID));
}

/** The matches to show; categorized ones are hidden when onlyUncategorized is on. */
export function visible(matches, onlyUncategorized) {
  return (matches ?? []).filter((m) => !onlyUncategorized || m.Category === "");
}

export function counts(matches) {
  const total = (matches ?? []).length;
  const uncategorized = (matches ?? []).filter((m) => m.Category === "").length;
  return { total, uncategorized, categorized: total - uncategorized };
}

/** Ticks or unticks every visible match in selection. */
export function toggleAll(selection, visibleMatches, on) {
  for (const m of visibleMatches) {
    if (on) selection.add(m.ID);
    else selection.delete(m.ID);
  }
}

/** The visible matches that are ticked. Hidden ticked rows don't count. */
export function selectedVisible(selection, visibleMatches) {
  return visibleMatches.filter((m) => selection.has(m.ID));
}

/** Splits comma-separated text into trimmed labels, without blanks or repeats. */
export function parseLabels(text) {
  const out = [];
  for (const part of text.split(",")) {
    const label = part.trim();
    if (label && !out.includes(label)) out.push(label);
  }
  return out;
}

/** The Apply button's text, e.g. Apply "Groceries" to 16 selected. */
export function applyButtonText(category, labels, n) {
  const parts = [];
  if (category) parts.push(`"${category}"`);
  if (labels.length) parts.push(`${category ? "and labels" : "labels"} "${labels.join(", ")}"`);
  return ["Apply", ...parts, "to", n, "selected"].join(" ");
}

/** Whether Apply can run: something to add and at least one row. */
export function canApply(category, labels, n) {
  return n > 0 && (category !== "" || labels.length > 0);
}

/** The line an empty matches table shows. total counts matches before the filter. */
export function emptyMatchesText(similar, total) {
  if (!similar.trim()) return "Pick a row from the queue, or type in Similar.";
  if (total === 0) return "No rows match.";
  return "Every match already has a category. Untick only uncategorized to see them.";
}

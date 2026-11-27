import test from "node:test";
import assert from "node:assert/strict";
import {
  initialSelection, visible, counts, toggleAll, selectedVisible, parseLabels, applyButtonText, canApply, emptyMatchesText,
} from "./categorize-state.js";

// 23 matches, ids 1..23; ids 5, 12 and 18 are already categorized.
const matches = Array.from({ length: 23 }, (_, i) => ({
  ID: i + 1,
  Category: [5, 12, 18].includes(i + 1) ? "Gifts" : "",
}));

test("counts", () => {
  assert.deepEqual(counts(matches), { total: 23, uncategorized: 20, categorized: 3 });
  assert.deepEqual(counts(null), { total: 0, uncategorized: 0, categorized: 0 });
});

test("initialSelection ticks only uncategorized rows", () => {
  const sel = initialSelection(matches);
  assert.equal(sel.size, 20);
  assert.ok(!sel.has(5) && sel.has(1));
});

test("visible hides categorized rows only when asked", () => {
  assert.equal(visible(matches, false).length, 23);
  assert.equal(visible(matches, true).length, 20);
  assert.deepEqual(visible(null, true), []);
});

test("selectedVisible counts only visible ticked rows", () => {
  const sel = initialSelection(matches);
  sel.add(5); // ticked but hidden by "only uncategorized"
  assert.equal(selectedVisible(sel, visible(matches, true)).length, 20);
  assert.equal(selectedVisible(sel, visible(matches, false)).length, 21);
});

test("button text after unticking four rows", () => {
  const sel = initialSelection(matches);
  for (const id of [1, 2, 3, 4]) sel.delete(id);
  const n = selectedVisible(sel, visible(matches, true)).length;
  assert.equal(applyButtonText("Groceries", [], n), 'Apply "Groceries" to 16 selected');
});

test("button text for labels only, and with both", () => {
  assert.equal(applyButtonText("", ["Acme"], 3), 'Apply labels "Acme" to 3 selected');
  assert.equal(applyButtonText("", ["Acme", "Maple Life"], 3), 'Apply labels "Acme, Maple Life" to 3 selected');
  assert.equal(applyButtonText("Salary", ["Acme"], 3), 'Apply "Salary" and labels "Acme" to 3 selected');
});

test("the button is disabled with no rows or nothing to apply", () => {
  assert.equal(canApply("Groceries", [], 16), true);
  assert.equal(canApply("", ["Acme"], 1), true);
  assert.equal(canApply("Groceries", [], 0), false);
  assert.equal(canApply("", [], 5), false);
});

test("toggleAll ticks and unticks the visible rows only", () => {
  const vis = visible(matches, true);
  const sel = new Set([5]);
  toggleAll(sel, vis, true);
  assert.equal(sel.size, 21);
  toggleAll(sel, vis, false);
  assert.deepEqual([...sel], [5]);
});

test("parseLabels splits, trims, drops blanks and repeats", () => {
  assert.deepEqual(parseLabels(" Acme, ,Maple Life,Acme"), ["Acme", "Maple Life"]);
  assert.deepEqual(parseLabels(""), []);
});

test("emptyMatchesText says what to do for each empty table", () => {
  assert.equal(emptyMatchesText("", 0), "Pick a row from the queue, or type in Similar.");
  assert.equal(emptyMatchesText("  ", 3), "Pick a row from the queue, or type in Similar.");
  assert.equal(emptyMatchesText("ACME", 0), "No rows match.");
  assert.equal(emptyMatchesText("ACME", 3), "Every match already has a category. Untick only uncategorized to see them.");
});

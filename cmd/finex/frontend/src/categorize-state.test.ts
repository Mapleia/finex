import test from "node:test";
import assert from "node:assert/strict";
import {
  initialSelection, byRecent, suggest, used, visible, counts, toggleAll, selectedVisible, applyButtonText, canApply, emptyMatchesText,
  isNear, rankSuggestions, resolveLabel, groupByWallet, typingOp, suggestionLine, redundantText, splitSuggestions,
} from "./categorize-state.ts";

// 23 matches, ids 1..23; ids 5, 12 and 18 are already categorized.
const matches = Array.from({ length: 23 }, (_, i) => ({
  ID: i + 1,
  Category: [5, 12, 18].includes(i + 1) ? "Gifts" : "",
}));

test("counts", () => {
  assert.deepEqual(counts(matches), { total: 23, uncategorized: 20, categorized: 3 });
});

test("initialSelection ticks only uncategorized rows", () => {
  const sel = initialSelection(matches);
  assert.equal(sel.size, 20);
  assert.ok(!sel.has(5) && sel.has(1));
});

test("visible hides categorized rows only when asked", () => {
  assert.equal(visible(matches, false).length, 23);
  assert.equal(visible(matches, true).length, 20);
});

test("selectedVisible counts only visible ticked rows", () => {
  const sel = initialSelection(matches);
  sel.add(5); // ticked but hidden by "only uncategorized"
  assert.equal(selectedVisible(sel, visible(matches, true)).length, 20);
  assert.equal(selectedVisible(sel, visible(matches, false)).length, 21);
});

test("button text for a category only, labels only, and both", () => {
  assert.equal(applyButtonText("Groceries", [], 16), 'Apply "Groceries" to 16 selected');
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

test("emptyMatchesText says what to do for each empty table", () => {
  assert.equal(emptyMatchesText("", 0), "Pick a row from the queue, or type in Description.");
  assert.equal(emptyMatchesText("  ", 3), "Pick a row from the queue, or type in Description.");
  assert.equal(emptyMatchesText("ACME", 0), "No rows match.");
  assert.equal(emptyMatchesText("ACME", 3), "Every match already has a category. Untick only uncategorized to see them.");
});

const known = ["Groceries", "Home", "Home office", "Shopping", "Gifts"];

test("rankSuggestions: prefix first, then contains, then near-duplicates", () => {
  assert.deepEqual(rankSuggestions("ho", known, []), ["Home", "Home office", "Shopping"]);
  assert.deepEqual(rankSuggestions("HOME", known, ["home"]), ["Home office"]);
  assert.deepEqual(rankSuggestions("Gift", known, []), ["Gifts"]);
  assert.deepEqual(rankSuggestions("Homes", known, []), ["Home"]);
  assert.deepEqual(rankSuggestions("Grocerise", known, []), []);
  assert.deepEqual(rankSuggestions("Shoping", known, []), ["Shopping"]);
  assert.deepEqual(rankSuggestions("zzz", known, []), []);
  assert.deepEqual(rankSuggestions("  ", known, []), []);
});

test("isNear: plural and one typo on 4+ letters, never equal", () => {
  assert.ok(isNear("Gift", "gifts"));
  assert.ok(isNear("car", "Cars"));
  assert.ok(isNear("Shoping", "Shopping"));
  assert.ok(isNear("Hpme", "Home"));
  assert.ok(!isNear("Hme", "Home"), "a typo needs 4+ letters");
  assert.ok(!isNear("home", "HOME"), "equal is not near");
  assert.ok(!isNear("Rent", "Gifts"));
  assert.ok(!isNear("", "Home"));
});

test("resolveLabel: existing spelling, near-duplicate prompt, repeats and blanks", () => {
  assert.deepEqual(resolveLabel("home", known, []), { kind: "add", label: "Home" });
  assert.deepEqual(resolveLabel(" Homes ", known, []), { kind: "ask", label: "Homes", suggest: "Home" });
  assert.deepEqual(resolveLabel("Travel", known, []), { kind: "add", label: "Travel" });
  assert.deepEqual(resolveLabel("HOME", known, ["Home"]), { kind: "skip" });
  assert.deepEqual(resolveLabel("   ", known, []), { kind: "skip" });
});

test("groupByWallet groups rows by wallet in order of first appearance", () => {
  const q = [
    { ID: 1, Wallet: "Amex" }, { ID: 2, Wallet: "WS" }, { ID: 3, Wallet: "Amex" }, { ID: 4, Wallet: "Visa" }, { ID: 5, Wallet: "WS" },
  ];
  const g = groupByWallet(q);
  assert.deepEqual(g.map((x) => x.wallet), ["Amex", "WS", "Visa"]);
  assert.deepEqual(g.map((x) => x.rows.map((r) => r.ID)), [[1, 3], [2, 5], [4]]);
});

test("typingOp: no amount is no condition; between counts from the first amount until the second is not below it", () => {
  assert.equal(typingOp("<", "  ", ""), "");
  assert.equal(typingOp("<", "50", ""), "<");
  assert.equal(typingOp("<", "0", ""), "");
  assert.equal(typingOp("between", "10", ""), ">=");
  assert.equal(typingOp("between", "100", "2"), ">=");
  assert.equal(typingOp("between", "10", "50"), "between");
});

test("a paired row is never ticked, by default, by Select all or as selected", () => {
  const rows = [{ ID: 1, Category: "", Paired: false }, { ID: 2, Category: "Transfer", Paired: true }, { ID: 3, Category: "", Paired: true }];
  assert.deepEqual([...initialSelection(rows)], [1]);
  const sel = new Set<number>();
  toggleAll(sel, rows, true);
  assert.deepEqual([...sel].sort(), [1]);
  assert.deepEqual(selectedVisible(new Set([1, 2, 3]), rows).map((m) => m.ID), [1]);
});

test("byRecent puts recently used options first, newest first, the rest in their order", () => {
  assert.deepEqual(byRecent(["Gifts", "Groceries", "Rent", "Food"], ["food", "Rent", "Gone"]), ["Food", "Rent", "Gifts", "Groceries"]);
});

test("suggest: blank lists every unchosen option by recency; typing ranks with recency inside each group", () => {
  const known = ["Gifts", "Groceries", "Rent", "Golf"];
  assert.deepEqual(suggest("", known, ["Rent"], ["Golf"]), ["Golf", "Gifts", "Groceries"]);
  assert.deepEqual(suggest("g", known, [], ["Groceries"]), ["Groceries", "Gifts", "Golf"]);
});

test("used moves the values to the front once each, ignoring case, and keeps at most max", () => {
  assert.deepEqual(used(["Rent", "Food", "Gifts"], ["food", "Golf", "Golf"], 4), ["food", "Golf", "Rent", "Gifts"]);
  assert.deepEqual(used(["Rent"], ["", " "], 4), ["Rent"]);
});

test("suggestionLine gives the pattern, category and evidence", () => {
  const s = { Pattern: "COFFEE", Category: "Food & Drinks", Agree: 3, Catch: 1, Kept: [] };
  assert.equal(suggestionLine(s), '"COFFEE" → Food & Drinks · 3 rows agree · would also catch 1 uncategorized');
});

test("suggestionLine names the exceptions that rules keep, with plurals by count", () => {
  const s = { Pattern: "COFFEE", Category: "Food & Drinks", Agree: 1, Catch: 0, Kept: [{ Rule: "SAMPLE COFFEE BEANS", Rows: 1 }] };
  assert.equal(suggestionLine(s), '"COFFEE" → Food & Drinks · 1 row agrees · 1 exception kept by rule "SAMPLE COFFEE BEANS"');
  const two = { ...s, Kept: [{ Rule: "A B", Rows: 2 }, { Rule: "C D", Rows: 1 }] };
  assert.match(suggestionLine(two), / · 3 exceptions kept by rules "A B", "C D"$/);
});

test("redundantText says how many rules the new one covers", () => {
  assert.equal(redundantText("COFFEE", [{ Pattern: "SAMPLE COFFEE" }, { Pattern: "MAPLE COFFEE BAR" }]),
    "COFFEE now covers 2 rules with the same category: SAMPLE COFFEE, MAPLE COFFEE BAR");
  assert.equal(redundantText("COFFEE", [{ Pattern: "SAMPLE COFFEE" }]),
    "COFFEE now covers 1 rule with the same category: SAMPLE COFFEE");
});

test("suggestionLine leaves out the catch when it would catch nothing new", () => {
  assert.equal(suggestionLine({ Pattern: "TRANSIT", Category: "Transport", Agree: 4, Catch: 0, Kept: [] }), '"TRANSIT" → Transport · 4 rows agree');
});

test("splitSuggestions shows the ones that catch a new row, keeping Go's order", () => {
  const s = (Pattern: string, Catch: number) => ({ Pattern, Category: "C", Agree: 3, Catch, Kept: [] });
  const all = [s("A", 5), s("B", 1), s("C", 0), s("D", 0)];
  assert.deepEqual(splitSuggestions(all), { catching: [all[0], all[1]], more: [all[2], all[3]] });
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { hasBackfill, exportSteps, importText, startingAmountText, filterRows, coverage, statusLabel, editLock, editCategory } from "./wallets-state.ts";

test("hasBackfill shows the section only when it has something to say", () => {
  const b = (over) => ({ Next: "", Marked: "", Missing: [], ...over });
  assert.equal(hasBackfill(b({})), false);
  assert.equal(hasBackfill(b({ Next: "Add the statement ending about 2024-01-31." })), true);
  assert.equal(hasBackfill(b({ Marked: "Marked as the first statement." })), true);
  assert.equal(hasBackfill(b({ Missing: [{ From: "2024-02-01", To: "2024-02-29" }] })), true);
});

const view = (over) => ({ App: "Spendee", Categories: true, StartingAmount: "", Wallet: "Wise CAD", Name: "Wise CAD 2026-11-27.csv", Mapping: ["Date → Date", "Type → Type"], NewCategories: [], ...over });

test("exportSteps without new categories", () => {
  const steps = exportSteps(view({}));
  assert.equal(steps.length, 6);
  assert.match(steps[0], /Wise CAD 2026-11-27\.csv/);
  assert.match(steps[1], /Wise CAD/);
  assert.match(steps[2], /Include first row/);
  assert.equal(steps[3], "Date → Date");
  assert.equal(steps[4], "Type → Type");
  assert.match(steps[5], /I imported it into Spendee/);
  assert.ok(!steps.some((s) => s.includes("Create a new Category")));
});

test("exportSteps with new categories", () => {
  const steps = exportSteps(view({ NewCategories: ["Severance"] }));
  assert.equal(steps.length, 7);
  assert.match(steps[5], /Create a new Category/);
  assert.match(steps[6], /I imported it into Spendee/);
});

const txn = (over) => ({ ID: 1, Date: "2026-01-02", Description: "x", Amount: "-1.00", Category: "Food", Labels: [], Exported: "2026-03-05", ...over });
const mixed = [
  txn({ ID: 1 }),
  txn({ ID: 2, Exported: "" }),
  txn({ ID: 3, Category: "" }),
  txn({ ID: 4, Category: " ", Exported: "" }),
];
const ids = (rows) => rows.map((r) => r.ID);

test("filterRows with no filter keeps every row, in order", () => {
  assert.deepEqual(ids(filterRows(mixed, { notExported: false, uncategorized: false })), [1, 2, 3, 4]);
});

test("filterRows hides rows only, per filter", () => {
  assert.deepEqual(ids(filterRows(mixed, { notExported: true, uncategorized: false })), [2, 4]);
  assert.deepEqual(ids(filterRows(mixed, { notExported: false, uncategorized: true })), [3, 4]);
});

test("filterRows with both filters keeps rows that match both", () => {
  assert.deepEqual(ids(filterRows(mixed, { notExported: true, uncategorized: true })), [4]);
});

test("coverage spans the earliest From to the latest To", () => {
  assert.equal(coverage([{ From: "2026-02-01", To: "2026-02-28" }, { From: "2026-01-01", To: "2026-01-31" }]), "2026-01-01 to 2026-02-28");
  assert.equal(coverage([]), "");
});

test("statusLabel names each statement status", () => {
  assert.equal(statusLabel("balanced"), "Balanced");
  assert.equal(statusLabel("red"), "Doesn't add up");
  assert.equal(statusLabel("accepted"), "Accepted");
});

test("editLock says why a row can't be edited, else empty", () => {
  assert.equal(editLock({ Exported: "", Held: false }), "");
  assert.equal(editLock({ Exported: "2026-03-05", Held: false }), "Exported");
  assert.equal(editLock({ Exported: "", Held: true }), "In a saved export");
});


test("editCategory: blank is uncategorized, a listed name is kept, anything else is refused", () => {
  const listed = ["Gifts", "Rent"];
  assert.deepEqual(editCategory("  ", listed), { category: "" });
  assert.deepEqual(editCategory(" Rent ", listed), { category: "Rent" });
  assert.deepEqual(editCategory("Rnet", listed), { error: "'Rnet' isn't one of your categories. Pick one from the list, or add it on Categorize first." });
});

test("startingAmountText names the amount and currency, or nothing when unknown", () => {
  assert.equal(startingAmountText("0.00", "CAD"), "Starting amount: 0.00 CAD");
  assert.equal(startingAmountText("", "CAD"), "");
});

test("exportSteps names the chosen app, never a fixed one", () => {
  const steps = exportSteps(view({ App: "YNAB" }));
  assert.match(steps[0], /^In YNAB, import a file/);
  assert.match(steps[5], /I imported it into YNAB/);
  assert.ok(!steps.some((s) => s.includes("Spendee")));
});

test("importText builds the app-named confirm, starting amount and new-category warning", () => {
  const t = importText(view({ App: "YNAB", StartingAmount: "12.50" }), "CAD");
  assert.equal(t.confirm, "I imported it into YNAB");
  assert.equal(t.starting, "Starting amount: 12.50 CAD. Set this as the starting balance in YNAB before you import.");
  assert.equal(t.newCategories, "");
  assert.equal(importText(view({ StartingAmount: "" }), "CAD").starting, "");
});

test("importText warns about new categories only when the app creates them", () => {
  const names = ["Gifts", "Rent"];
  assert.equal(importText(view({ NewCategories: names }), "CAD").newCategories,
    "Spendee will create these categories: Gifts, Rent. Check for typos.");
  assert.equal(importText(view({ Categories: false, NewCategories: names }), "CAD").newCategories, "");
  assert.equal(importText(view({ NewCategories: [] }), "CAD").newCategories, "");
});

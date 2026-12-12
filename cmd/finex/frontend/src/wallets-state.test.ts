import { test } from "node:test";
import assert from "node:assert/strict";
import { hasBackfill, walletState, stateLabel, canExport, canAccept, exportSteps, filterRows, coverage, statusLabel, editLock, missingLabel, editCategory } from "./wallets-state.ts";

const wallet = (over) => ({ Blockers: [], Unexported: 3, Uncategorized: 0, ...over });

test("walletState", () => {
  assert.equal(walletState(wallet({ Blockers: [{ StatementID: 1, Period: "2024-01-01 to 2024-01-31" }] })), "red");
  assert.equal(walletState(wallet({ Incomplete: true, Blockers: [{ StatementID: 1, Period: "2024-01-01 to 2024-01-31" }] })), "red");
  assert.equal(walletState(wallet({ Incomplete: true, Uncategorized: 2 })), "incomplete");
  assert.equal(walletState(wallet({ Uncategorized: 2 })), "uncategorized");
  assert.equal(walletState(wallet({ Unexported: 0 })), "nothing new");
  assert.equal(walletState(wallet({})), "ready");
  assert.equal(walletState(wallet({ Blockers: null })), "ready");
});

test("canExport only when ready", () => {
  assert.equal(canExport(wallet({})), true);
  assert.equal(canExport(wallet({ Uncategorized: 1 })), false);
  assert.equal(canExport(wallet({ Unexported: 0 })), false);
  assert.equal(canExport(wallet({ Incomplete: true })), false);
});

test("canAccept needs a non-blank note", () => {
  assert.equal(canAccept("  "), false);
  assert.equal(canAccept(""), false);
  assert.equal(canAccept(undefined), false);
  assert.equal(canAccept(" checked "), true);
});

test("hasBackfill shows the section only when it has something to say", () => {
  const b = (over) => ({ Next: "", Marked: "", Missing: [], ...over });
  assert.equal(hasBackfill(b({})), false);
  assert.equal(hasBackfill(b({ Next: "Add the statement ending about 2024-01-31." })), true);
  assert.equal(hasBackfill(b({ Marked: "Marked as the first statement." })), true);
  assert.equal(hasBackfill(b({ Missing: [{ From: "2024-02-01", To: "2024-02-29" }] })), true);
});

const view = (over) => ({ Wallet: "Wise CAD", Name: "Wise CAD 2026-11-27.csv", Mapping: ["Date → Date", "Type → Type"], NewCategories: [], ...over });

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

test("stateLabel gives plain words for every state walletState returns", () => {
  const got = [
    wallet({ Blockers: [{ StatementID: 1, Period: "2024-01-01 to 2024-01-31" }] }),
    wallet({ Incomplete: true }),
    wallet({ Uncategorized: 2 }),
    wallet({ Unexported: 0 }),
    wallet({}),
  ].map((w) => stateLabel(walletState(w)));
  assert.deepEqual(got, ["Doesn't add up", "Missing statements", "Uncategorized", "Nothing new", "Ready"]);
});

test("stateLabel has no label for an unknown state", () => {
  assert.equal(stateLabel("bogus"), undefined);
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
  assert.deepEqual(ids(filterRows(mixed, { notInSpendee: false, uncategorized: false })), [1, 2, 3, 4]);
});

test("filterRows hides rows only, per filter", () => {
  assert.deepEqual(ids(filterRows(mixed, { notInSpendee: true, uncategorized: false })), [2, 4]);
  assert.deepEqual(ids(filterRows(mixed, { notInSpendee: false, uncategorized: true })), [3, 4]);
});

test("filterRows with both filters keeps rows that match both", () => {
  assert.deepEqual(ids(filterRows(mixed, { notInSpendee: true, uncategorized: true })), [4]);
});

test("filterRows does not change its input and can return nothing", () => {
  const before = JSON.stringify(mixed);
  assert.deepEqual(filterRows([txn({})], { notInSpendee: true, uncategorized: false }), []);
  filterRows(mixed, { notInSpendee: true, uncategorized: true });
  assert.equal(JSON.stringify(mixed), before);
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
  assert.equal(editLock({ Exported: "2026-03-05", Held: false }), "In Spendee");
  assert.equal(editLock({ Exported: "", Held: true }), "In a saved export");
});

test("missingLabel is empty for none, else a count", () => {
  assert.equal(missingLabel(0), "");
  assert.equal(missingLabel(1), "1 missing");
  assert.equal(missingLabel(3), "3 missing");
});


test("editCategory: blank is uncategorized, a listed name is kept, anything else is refused", () => {
  const listed = ["Gifts", "Rent"];
  assert.deepEqual(editCategory("  ", listed), { category: "" });
  assert.deepEqual(editCategory(" Rent ", listed), { category: "Rent" });
  assert.deepEqual(editCategory("Rnet", listed), { error: "'Rnet' isn't one of your categories. Pick one from the list, or add it on Categorize first." });
});

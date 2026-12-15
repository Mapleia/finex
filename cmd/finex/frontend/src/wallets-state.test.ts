import { test } from "node:test";
import assert from "node:assert/strict";
import { balanceText, hasBackfill, exportSteps, importText, startingAmountText, filterRows, coverage, statusLabel, editLock, editCategory, groupByYear, defaultYear, nextProblem, removeFileText, removedFile } from "./wallets-state.ts";

test("hasBackfill shows the section only when it has something to say", () => {
  const b = (over) => ({ Next: "", Marked: "", Missing: [], ...over });
  assert.equal(hasBackfill(b({})), false);
  assert.equal(hasBackfill(b({ Next: "Add the statement ending about 2024-01-31." })), true);
  assert.equal(hasBackfill(b({ Marked: "Marked as the first statement." })), true);
  assert.equal(hasBackfill(b({ Missing: [{ From: "2024-02-01", To: "2024-02-29" }] })), true);
});

const view = (over) => ({ App: "Spendee", Categories: true, StartingAmount: "", Wallet: "Wise CAD", Name: "Wise CAD 2026-11-27.csv", Steps: ["Pick the wallet \"Wise CAD\".", "Date → Date"], NewCategories: [], ...over });

test("exportSteps puts the format's steps between the generic first and last", () => {
  const steps = exportSteps(view({ App: "YNAB" }));
  assert.equal(steps.length, 4);
  assert.match(steps[0], /^In YNAB, import a file and upload "Wise CAD 2026-11-27\.csv"/);
  assert.deepEqual(steps.slice(1, 3), view({}).Steps);
  assert.match(steps[3], /I imported it into YNAB/);
  assert.ok(!steps.some((s) => s.includes("Spendee")));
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

test("balanceText gives the amount, its date and how it compares with the bank", () => {
  const b = (over) => ({ Amount: "82.00", Date: "2026-02-28", Bank: "82.00", OffBy: "", Contributions: false, ...over });
  assert.deepEqual(balanceText(b({}), "CAD"), { label: "Balance", amount: "82.00 CAD", detail: "on 2026-02-28, matches the newest statement", off: false });
  assert.deepEqual(balanceText(b({ Bank: "99.99", OffBy: "17.99" }), "CAD"),
    { label: "Balance", amount: "82.00 CAD", detail: "on 2026-02-28. The newest statement says 99.99 CAD, off by 17.99 CAD", off: true });
  const accepted = balanceText(b({ Bank: "99.99", OffBy: "17.99", Accepted: true }), "CAD");
  assert.equal(accepted?.off, false, "an accepted gap isn't an error");
  assert.match(accepted?.detail ?? "", /off by 17.99 CAD$/);
  assert.equal(balanceText(b({ Bank: "" }), "CAD")?.detail, "on 2026-02-28");
  assert.equal(balanceText(b({ Bank: "", Contributions: true }), "CAD")?.label, "Net contributions");
  assert.equal(balanceText(b({ Amount: "" }), "CAD"), undefined);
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
});

const stmt = (From, Status = "balanced") => ({ From, Status });

test("groupByYear groups by the From date's year, newest year first, with counts and a red flag", () => {
  const groups = groupByYear([stmt("2025-01-01"), stmt("2026-02-01"), stmt("2025-12-01", "red"), stmt("2026-01-01", "accepted")] as any);
  assert.deepEqual(groups.map((g) => [g.year, g.blocks.length, g.red]), [["2026", 2, false], ["2025", 2, true]]);
  assert.deepEqual(groups[1].blocks.map((b) => b.From), ["2025-01-01", "2025-12-01"]);
  assert.deepEqual(groupByYear([]), []);
});

test("a statement that runs over New Year belongs to the year it starts in", () => {
  const spans = { From: "2025-12-15", To: "2026-01-14", Status: "balanced" };
  assert.deepEqual(groupByYear([spans] as any).map((g) => g.year), ["2025"]);
});

test("defaultYear: a remembered year wins, else the newest red year, else the newest", () => {
  const years = groupByYear([stmt("2026-01-01"), stmt("2025-01-01", "red"), stmt("2024-01-01", "red")] as any);
  assert.equal(defaultYear(years, "2024"), "2024");
  assert.equal(defaultYear(years, undefined), "2025");
  assert.equal(defaultYear(years, "2019"), "2025");
  const clean = groupByYear([stmt("2025-01-01"), stmt("2026-01-01")] as any);
  assert.equal(defaultYear(clean, undefined), "2026");
  assert.equal(defaultYear([], undefined), "");
});

test("nextProblem walks the red statements newest year first and wraps", () => {
  const red = (ID: number, From: string) => ({ ID, From, Status: "red" });
  const groups = groupByYear([red(1, "2025-03-01"), { ID: 2, From: "2026-01-01", Status: "balanced" }, red(3, "2026-02-01"), red(4, "2025-05-01")] as any);
  assert.deepEqual(nextProblem(groups, undefined), { year: "2026", id: 3 });
  assert.deepEqual(nextProblem(groups, 3), { year: "2025", id: 1 });
  assert.deepEqual(nextProblem(groups, 1), { year: "2025", id: 4 });
  assert.deepEqual(nextProblem(groups, 4), { year: "2026", id: 3 });
  assert.equal(nextProblem(groupByYear([{ ID: 2, From: "2026-01-01", Status: "balanced" }] as any), undefined), undefined);
});

test("removeFileText counts the band's own file, so same-named copies differ", () => {
  const b = { File: "jan.pdf", FileStatements: 1, FileRows: 4 };
  assert.equal(removeFileText(b), "Remove jan.pdf: 1 statement, 4 rows. A backup is saved first. Categories you set by hand on these rows are lost; rules apply again when you import the file.");
  assert.match(removeFileText({ ...b, FileRows: 0 }), /^Remove jan\.pdf: 1 statement, 0 rows\. /);
});

test("removedFile says what Go removed", () => {
  assert.equal(removedFile({ Name: "jan.pdf", Statements: 2, Rows: 1 }), "Removed jan.pdf: 2 statements, 1 row.");
});

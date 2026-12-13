import { test } from "node:test";
import assert from "node:assert/strict";
import { categoryEdits, deleteLabelText, exportedNote, deletedText } from "./categories-state.ts";

test("categoryEdits trims, keeps every loaded row and drops blank or repeated new rows", () => {
  assert.deepEqual(categoryEdits([
    { Was: "Food", Name: " Dining " },
    { Was: "", Name: "" },
    { Was: "", Name: " Salary " },
    { Was: "", Name: "Salary" },
    { Was: "", Name: "Rent" },
    { Was: "Rent", Name: "Rent" },
    { Was: "Gifts", Name: " " },
  ]), [
    { Was: "Food", Name: "Dining" },
    { Was: "", Name: "Salary" },
    { Was: "Rent", Name: "Rent" },
    { Was: "Gifts", Name: "" },
  ]);
  assert.deepEqual(categoryEdits([]), []);
});

test("deleteLabelText uses singular and plural", () => {
  assert.equal(deleteLabelText({ Name: "Homs", Rows: 12, Rules: 1 }), "Delete 'Homs' from 12 rows and 1 rule?");
  assert.equal(deleteLabelText({ Name: "Homs", Rows: 1, Rules: 0 }), "Delete 'Homs' from 1 row and 0 rules?");
});

test("exportedNote is empty without exported rows", () => {
  assert.equal(exportedNote({ Exported: 0 }), "");
  assert.equal(exportedNote({ Exported: 3 }), "3 rows are already in Spendee; change the label there too.");
  assert.equal(exportedNote({ Exported: 1 }), "1 row is already in Spendee; change the label there too.");
});

test("deletedText reports rows, rules, deleted rules and rows in Spendee", () => {
  assert.equal(deletedText("Homs", { Rows: 12, InSpendee: 0, Rules: 1, RulesDeleted: 0 }), "Deleted 'Homs' from 12 rows and 1 rule.");
  assert.equal(deletedText("Homs", { Rows: 1, Rules: 1, RulesDeleted: 1 }),
    "Deleted 'Homs' from 1 row and 2 rules. 1 rule had nothing left and was deleted.");
  assert.equal(deletedText("Homs", { Rows: 5, InSpendee: 3, Rules: 0 }),
    "Deleted 'Homs' from 5 rows and 0 rules. Of those rows, 3 rows are already in Spendee; change the label there too.");
  assert.equal(deletedText("Homs", { Rows: 5, InSpendee: 1, Rules: 0 }),
    "Deleted 'Homs' from 5 rows and 0 rules. Of those rows, 1 row is already in Spendee; change the label there too.");
});

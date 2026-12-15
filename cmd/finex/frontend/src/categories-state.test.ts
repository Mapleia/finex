import { test } from "node:test";
import assert from "node:assert/strict";
import { addEdits, deleteCategoryText, deleteEdits, deleteLabelText, exportedNote, deletedText, renameEdits } from "./categories-state.ts";

const list = ["Food", "Rent", "Transfer"];
const keep = (n: string) => ({ Was: n, Name: n });

test("renameEdits sends every category, only the renamed one under its new name, trimmed", () => {
  assert.deepEqual(renameEdits(list, "Rent", " Housing "), [keep("Food"), { Was: "Rent", Name: "Housing" }, keep("Transfer")]);
});

test("deleteEdits leaves the deleted category out, so Go removes it", () => {
  assert.deepEqual(deleteEdits(list, "Rent"), [keep("Food"), keep("Transfer")]);
});

test("addEdits appends a new row, trimmed; a blank or repeated name is left for Go to refuse", () => {
  assert.deepEqual(addEdits(list, " Gifts "), [...list.map(keep), { Was: "", Name: "Gifts" }]);
  assert.deepEqual(addEdits(list, "  ").at(-1), { Was: "", Name: "" });
});

test("deleteCategoryText counts the rows and rules it changes and says exported rows keep the category", () => {
  assert.equal(deleteCategoryText({ Name: "Food", Rows: 214, Rules: 3, Exported: 200 }),
    "14 rows become uncategorized and 3 rules are deleted. Rows already exported keep their category.");
  assert.equal(deleteCategoryText({ Name: "Food", Rows: 1, Rules: 1, Exported: 0 }),
    "1 row becomes uncategorized and 1 rule is deleted. Rows already exported keep their category.");
  assert.equal(deleteCategoryText({ Name: "Food", Rows: 0, Rules: 0, Exported: 0 }),
    "0 rows become uncategorized and 0 rules are deleted. Rows already exported keep their category.");
});

test("deleteLabelText uses singular and plural", () => {
  assert.equal(deleteLabelText({ Name: "Homs", Rows: 12, Rules: 1, Exported: 0 }), "Delete 'Homs' from 12 rows and 1 rule?");
  assert.equal(deleteLabelText({ Name: "Homs", Rows: 1, Rules: 0, Exported: 0 }), "Delete 'Homs' from 1 row and 0 rules?");
});

test("exportedNote is empty without exported rows", () => {
  assert.equal(exportedNote(0), "");
  assert.equal(exportedNote(3), "3 rows are already exported; change the label in the app too.");
  assert.equal(exportedNote(1), "1 row is already exported; change the label in the app too.");
});

test("deletedText reports rows, rules, deleted rules and exported rows", () => {
  assert.equal(deletedText("Homs", { Rows: 12, Exported: 0, Rules: 1, RulesDeleted: 0 }), "Deleted 'Homs' from 12 rows and 1 rule.");
  assert.equal(deletedText("Homs", { Rows: 1, Exported: 0, Rules: 1, RulesDeleted: 1 }),
    "Deleted 'Homs' from 1 row and 2 rules. 1 rule had nothing left and was deleted.");
  assert.equal(deletedText("Homs", { Rows: 5, Exported: 3, Rules: 0, RulesDeleted: 0 }),
    "Deleted 'Homs' from 5 rows and 0 rules. Of those rows, 3 rows are already exported; change the label in the app too.");
});

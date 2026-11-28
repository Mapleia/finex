import { test } from "node:test";
import assert from "node:assert/strict";
import {
  kindsFor, formatsFor, blankForm, formFromAccount, lockedFields, canRemove,
  cleanCategories, onboardingStep, deleteLabelText, exportedNote, deletedText,
} from "./setup-state.js";

const options = {
  Institutions: [
    { Name: "RBC", Kinds: [{ Kind: "credit", Formats: [{ ParserID: "rbc-visa-pdf", Format: "PDF" }] }] },
    { Name: "Wise", Kinds: [{ Kind: "multicurrency", Formats: [{ ParserID: "wise-balance-csv", Format: "CSV" }] }] },
  ],
  Currencies: ["CAD"],
};

test("kindsFor and formatsFor follow the chosen institution and kind", () => {
  assert.deepEqual(kindsFor(options, "Wise"), ["multicurrency"]);
  assert.deepEqual(kindsFor(options, "Nobody"), []);
  assert.deepEqual(formatsFor(options, "RBC", "credit"), [{ ParserID: "rbc-visa-pdf", Format: "PDF" }]);
  assert.deepEqual(formatsFor(options, "RBC", "multicurrency"), []);
});

test("blankForm is a new account", () => {
  const f = blankForm();
  assert.equal(f.ID, "");
  assert.deepEqual(f.Formats, []);
});

test("formFromAccount copies the form fields and drops the view fields", () => {
  const view = { ID: "a", Institution: "Wise", Kind: "multicurrency", Formats: ["x"], Currency: "CAD",
    Wallet: "W", Match: "1", Start: "", Exported: true, Statements: 3 };
  const f = formFromAccount(view);
  assert.equal(f.Exported, undefined);
  assert.deepEqual(f.Formats, ["x"]);
  assert.notEqual(f.Formats, view.Formats);
});

test("an exported account locks its currency and can't be removed", () => {
  assert.deepEqual(lockedFields({ Exported: true }), ["currency"]);
  assert.deepEqual(lockedFields({ Exported: false }), []);
  assert.equal(canRemove({ Exported: true }), false);
  assert.equal(canRemove({ Exported: false }), true);
});

test("cleanCategories trims, drops blanks and repeats", () => {
  assert.deepEqual(cleanCategories(["Food & Drink", "", " Salary ", "Salary"]), ["Food & Drink", "Salary"]);
  assert.deepEqual(cleanCategories([]), []);
  assert.deepEqual(cleanCategories(null), []);
});

test("onboardingStep", () => {
  assert.equal(onboardingStep([], []), "accounts");
  assert.equal(onboardingStep(null, null), "accounts");
  assert.equal(onboardingStep([{}], []), "categories");
  assert.equal(onboardingStep([{}], ["Food"]), "done");
});


test("deleteLabelText uses singular and plural", () => {
  assert.equal(deleteLabelText({ Name: "Homs", Rows: 12, Rules: 1 }), "Delete 'Homs' from 12 rows and 1 rule?");
  assert.equal(deleteLabelText({ Name: "Homs", Rows: 1, Rules: 0 }), "Delete 'Homs' from 1 row and 0 rules?");
});

test("exportedNote is empty without exported rows", () => {
  assert.equal(exportedNote({ Exported: 0 }), "");
  assert.equal(exportedNote({ Exported: 3 }), "3 rows are already in Spendee and keep it; change those in Spendee.");
  assert.equal(exportedNote({ Exported: 1 }), "1 row is already in Spendee and keeps it; change that in Spendee.");
});

test("deletedText reports the result and any skipped exported rows", () => {
  assert.equal(deletedText("Homs", { Rows: 12, Rules: 1, SkippedExported: 0 }), "Deleted 'Homs' from 12 rows and 1 rule.");
  assert.equal(deletedText("Homs", { Rows: 1, Rules: 2 }), "Deleted 'Homs' from 1 row and 2 rules.");
  assert.equal(deletedText("Homs", { Rows: 5, Rules: 0, SkippedExported: 3 }),
    "Deleted 'Homs' from 5 rows and 0 rules. 3 rows already in Spendee keep it.");
  assert.equal(deletedText("Homs", { Rows: 5, Rules: 0, SkippedExported: 1 }),
    "Deleted 'Homs' from 5 rows and 0 rules. 1 row already in Spendee keeps it.");
});

import { test } from "node:test";
import assert from "node:assert/strict";
import {
  kindsFor, formatsFor, blankForm, formFromAccount, lockedFields, canRemove,
  categoriesFromText, categoriesToText, onboardingStep,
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

test("categoriesFromText trims, drops blanks and repeats", () => {
  assert.deepEqual(categoriesFromText("Food & Drink\n\n Salary \nSalary"), ["Food & Drink", "Salary"]);
  assert.deepEqual(categoriesFromText(""), []);
  assert.equal(categoriesToText(["Food", "Salary"]), "Food\nSalary");
  assert.equal(categoriesToText(null), "");
});

test("onboardingStep", () => {
  assert.equal(onboardingStep([], []), "accounts");
  assert.equal(onboardingStep(null, null), "accounts");
  assert.equal(onboardingStep([{}], []), "categories");
  assert.equal(onboardingStep([{}], ["Food"]), "done");
});

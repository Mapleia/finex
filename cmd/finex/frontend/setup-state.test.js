import { test } from "node:test";
import assert from "node:assert/strict";
import {
  kindsFor, formatsFor, blankForm, formFromAccount, lockedFields, canRemove,
  cleanCategories, onboardingStep, fieldFor,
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

test("fieldFor picks the field a save error names first", () => {
  assert.equal(fieldFor("account Wallet is empty"), "Wallet");
  assert.equal(fieldFor("account Formats: parser \"x\" does not handle Kind \"y\""), "Formats");
  assert.equal(fieldFor("account Institution \"A\" does not match parser \"b\""), "Institution");
  assert.equal(fieldFor("start \"x\" is not a date like 2024-01-31"), "Start");
  assert.equal(fieldFor("account Currency \"XYZ\" is not supported"), "Currency");
  assert.equal(fieldFor("the ledger is busy"), "Wallet");
  assert.equal(fieldFor(""), "Wallet");
});

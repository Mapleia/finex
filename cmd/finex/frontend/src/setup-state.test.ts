import { test } from "node:test";
import assert from "node:assert/strict";
import {
  kindsFor, formatsFor, blankForm, formFromAccount, lockedFields, canRemove,
  categoryEdits, onboardingStep, deleteLabelText, exportedNote, deletedText, formFor, keepForm, MIRRORED,
} from "./setup-state.ts";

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

test("Go's CurrencyLock locks the currency; an exported account can't be removed", () => {
  assert.deepEqual(lockedFields({ CurrencyLock: "Account Currency can't change: it has rows paired as transfers in CAD." }), ["currency"]);
  assert.deepEqual(lockedFields({ CurrencyLock: "" }), []);
  assert.deepEqual(lockedFields({}), []);
  assert.equal(canRemove({ Exported: true }), false);
  assert.equal(canRemove({ Exported: false }), true);
});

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

test("a mirrored form keeps the Institution text and clears Formats and Match", () => {
  const f = formFor(options, { ...blankForm(), Institution: "Cash jar", Kind: "credit", Formats: ["x"], Match: "1234" }, MIRRORED);
  assert.equal(MIRRORED, "mirrored");
  assert.deepEqual([f.Kind, f.Institution, f.Formats, f.Match], ["mirrored", "Cash jar", [], ""]);
});

test("leaving mirrored keeps Institution only when it is a supported one", () => {
  const mirrored = { ...blankForm(), Kind: MIRRORED };
  assert.equal(formFor(options, { ...mirrored, Institution: "Cash jar" }, "").Institution, "");
  assert.equal(formFor(options, { ...mirrored, Institution: "RBC" }, "credit").Institution, "RBC");
});

test("formFor keeps Currency, Wallet, Start and ID, for a mirrored form and any other", () => {
  const form = { ...blankForm(), ID: "a1", Wallet: "Cash jar", Currency: "CAD", Start: "2026-01-01", Institution: "RBC" };
  for (const kind of [MIRRORED, "credit"]) {
    const f = formFor(options, form, kind);
    assert.deepEqual([f.ID, f.Wallet, f.Currency, f.Start], ["a1", "Cash jar", "CAD", "2026-01-01"], kind);
  }
});

test("keepForm keeps a form for a new account or for an account still there, and blanks any other", () => {
  const acct = { ...blankForm(), ID: "a1" };
  const draft = { ...blankForm(), Wallet: "Draft" };
  assert.equal(keepForm(draft, []), draft);
  assert.equal(keepForm(acct, [{ ID: "a1" }]), acct);
  assert.deepEqual(keepForm(acct, [{ ID: "a2" }]), blankForm());
  assert.deepEqual(keepForm(acct, []), blankForm());
});

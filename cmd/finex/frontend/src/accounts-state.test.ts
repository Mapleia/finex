import { test } from "node:test";
import assert from "node:assert/strict";
import { kindsFor, formatsFor, blankForm, formFromAccount, formFor, MIRRORED } from "./accounts-state.ts";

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

test("formFromAccount copies the form fields and drops the view fields", () => {
  const view = { ID: "a", Institution: "Wise", Kind: "multicurrency", Formats: ["x"], Currency: "CAD",
    Wallet: "W", Match: "1", Start: "", Exported: true, Statements: 3 };
  const f = formFromAccount(view);
  assert.equal(f.Exported, undefined);
  assert.deepEqual(f.Formats, ["x"]);
  assert.notEqual(f.Formats, view.Formats);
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

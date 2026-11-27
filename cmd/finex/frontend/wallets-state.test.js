import { test } from "node:test";
import assert from "node:assert/strict";
import { blockersByStatement, walletState, stateLabel, canExport, canAccept, exportSteps } from "./wallets-state.js";

const wallet = (over) => ({ Blockers: [], Unexported: 3, Uncategorized: 0, ...over });

test("walletState", () => {
  assert.equal(walletState(wallet({ Blockers: [{ StatementID: 1, Reason: "x" }] })), "red");
  assert.equal(walletState(wallet({ Uncategorized: 2 })), "uncategorized");
  assert.equal(walletState(wallet({ Unexported: 0 })), "nothing new");
  assert.equal(walletState(wallet({})), "ready");
  assert.equal(walletState(wallet({ Blockers: null })), "ready");
});

test("canExport only when ready", () => {
  assert.equal(canExport(wallet({})), true);
  assert.equal(canExport(wallet({ Uncategorized: 1 })), false);
  assert.equal(canExport(wallet({ Unexported: 0 })), false);
});

test("canAccept needs a non-blank note", () => {
  assert.equal(canAccept("  "), false);
  assert.equal(canAccept(""), false);
  assert.equal(canAccept(undefined), false);
  assert.equal(canAccept(" checked "), true);
});

test("blockersByStatement groups reasons by statement", () => {
  const got = blockersByStatement(wallet({
    Blockers: [
      { StatementID: 7, Reason: "has problems" },
      { StatementID: 9, Reason: "has problems too" },
      { StatementID: 7, Reason: "doesn't open where the one before closed" },
    ],
  }));
  assert.deepEqual(got, [
    { StatementID: 7, Reasons: ["has problems", "doesn't open where the one before closed"] },
    { StatementID: 9, Reasons: ["has problems too"] },
  ]);
  assert.deepEqual(blockersByStatement(wallet({ Blockers: null })), []);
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
    wallet({ Blockers: [{ StatementID: 1, Reason: "x" }] }),
    wallet({ Uncategorized: 2 }),
    wallet({ Unexported: 0 }),
    wallet({}),
  ].map((w) => stateLabel(walletState(w)));
  assert.deepEqual(got, ["Doesn't add up", "Uncategorized", "Nothing new", "Ready"]);
});

test("stateLabel has no label for an unknown state", () => {
  assert.equal(stateLabel("bogus"), undefined);
});

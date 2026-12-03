import { test } from "node:test";
import assert from "node:assert/strict";
import { upsertFile, canCommit, canRetry, commitLabel, statusText, needsInput, editsFromForm, commitText, headerAccount } from "./files-state.ts";

test("upsertFile replaces by SHA and appends new files", () => {
  const a = { SHA: "a", Status: "needs-account" };
  const b = { SHA: "b", Status: "balanced" };
  const list = upsertFile(upsertFile([], a), b);
  assert.deepEqual(list, [a, b]);
  const a2 = { SHA: "a", Status: "balanced" };
  assert.deepEqual(upsertFile(list, a2), [a2, b]);
  assert.deepEqual(list, [a, b], "the input list is not changed");
});

test("upsertFile always appends a view without a SHA", () => {
  const n = { SHA: "", Status: "error" };
  assert.equal(upsertFile(upsertFile([], n), { ...n }).length, 2);
  assert.equal(upsertFile(null, n).length, 1);
});

test("canCommit is true only for red or balanced", () => {
  for (const s of ["red", "balanced"]) assert.equal(canCommit({ Status: s }), true, s);
  for (const s of ["duplicate", "unsupported", "error", "needs-account", "needs-period", "refused", "committed", ""])
    assert.equal(canCommit({ Status: s }), false, s);
});

test("canRetry is true only for error or unsupported", () => {
  for (const s of ["error", "unsupported"]) assert.equal(canRetry({ Status: s }), true, s);
  for (const s of ["duplicate", "needs-account", "needs-period", "refused", "red", "balanced", "committed", ""])
    assert.equal(canRetry({ Status: s }), false, s);
});

test("statusText names every status", () => {
  for (const s of ["duplicate", "unsupported", "error", "needs-account", "needs-period", "refused", "red", "balanced", "committed"])
    assert.notEqual(statusText(s), s, s);
});

test("needsInput", () => {
  const st = { AccountID: "a", Candidates: [{ ID: "a" }], NeedsPeriod: false };
  assert.equal(needsInput({ Status: "balanced", Statements: [st] }), false);
  assert.equal(needsInput({ Status: "needs-account", Statements: [{ ...st, Candidates: [{ ID: "a" }, { ID: "b" }] }] }), true);
  assert.equal(needsInput({ Status: "needs-account", Statements: [{ ...st, AccountID: "" }] }), true, "one candidate, not picked");
  assert.equal(needsInput({ Status: "needs-period", Statements: [{ ...st, NeedsPeriod: true }] }), true);
  assert.equal(needsInput({ Status: "committed", Statements: [{ ...st, NeedsPeriod: true }] }), false);
});

test("editsFromForm takes form values and keeps the rest", () => {
  const view = {
    Statements: [
      { Index: 0, AccountID: "", From: "", To: "", NeedsPeriod: true },
      { Index: 1, AccountID: "visa", From: "2021-04-07", To: "2021-05-06", NeedsPeriod: false },
    ],
  };
  const got = editsFromForm(view, { "account-0": "cad", "from-0": " 2021-01-01 ", "to-0": "2021-01-31" });
  assert.deepEqual(got, [
    { Index: 0, AccountID: "cad", From: "2021-01-01", To: "2021-01-31" },
    { Index: 1, AccountID: "visa", From: "2021-04-07", To: "2021-05-06" },
  ]);
});

test("commitLabel says Commit anyway only for a red file", () => {
  assert.equal(commitLabel({ Status: "red" }), "Commit anyway");
  assert.equal(commitLabel({ Status: "balanced" }), "Commit");
  assert.equal(commitLabel({}), "Commit");
});

test("commitText gives the card's stored count and the toast's ledger-wide counts", () => {
  assert.deepEqual(commitText({ AlreadyKnown: 6, Categorized: 4, Paired: 2 }),
    { stored: "6 already stored", ledger: "4 rows categorized, 2 pairs made" });
  assert.deepEqual(commitText({ AlreadyKnown: 0, Categorized: 1, Paired: 0 }), { stored: "", ledger: "1 row categorized" });
  assert.deepEqual(commitText({ AlreadyKnown: 0, Categorized: 0, Paired: 1 }), { stored: "", ledger: "1 pair made" });
  assert.deepEqual(commitText({ AlreadyKnown: 0, Categorized: 0, Paired: 0 }), { stored: "", ledger: "" });
});

test("headerAccount names a one-statement file's settled account", () => {
  const st = { Account: "91001", AccountID: "a", Candidates: [{ ID: "a", Wallet: "Test card" }], NeedsPeriod: false };
  assert.equal(headerAccount({ Status: "balanced", Statements: [st] }), "Test card (91001)");
  assert.equal(headerAccount({ Status: "balanced", Statements: [{ ...st, Account: "" }] }), "Test card");
  assert.equal(headerAccount({ Status: "needs-account", Statements: [{ ...st, AccountID: "" }] }), "", "still being picked");
  assert.equal(headerAccount({ Status: "balanced", Statements: [st, { ...st, Index: 1 }] }), "", "several statements");
});

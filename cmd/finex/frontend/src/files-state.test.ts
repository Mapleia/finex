import { test } from "node:test";
import assert from "node:assert/strict";
import { upsertFile, canCommit, canRetry, commitLabel, statusText, needsInput, editsFromForm, resultChips } from "./files-state.ts";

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

test("resultChips lists the non-zero outcomes in order", () => {
  assert.deepEqual(resultChips({ New: 26, AlreadyKnown: 3, Categorized: 4, Paired: 2 }),
    ["26 new", "3 already stored", "4 categorized", "2 paired"]);
  assert.deepEqual(resultChips({ New: 26, AlreadyKnown: 0, Categorized: 0, Paired: 0 }), ["26 new"]);
  assert.deepEqual(resultChips({ New: 12, AlreadyKnown: 6, Categorized: 0, Paired: 0 }), ["12 new", "6 already stored"]);
  assert.deepEqual(resultChips({ New: 0, AlreadyKnown: 0, Categorized: 0, Paired: 0 }), []);
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { upsertFile, canCommit, canRetry, commitLabel, statusText, needsInput, editsFromForm, commitText, headerAccount, readingLine, none, select, selectAll, prune, bulkPlan, bulkNote, bulkResult, needsNewWallet, waitingStatements } from "./files-state.ts";

test("upsertFile replaces by ID, then by SHA, and appends new files", () => {
  const a = { ID: "f1", SHA: "", Status: "reading" };
  const b = { ID: "f2", SHA: "b", Status: "committed" };
  const list = upsertFile(upsertFile([], a), b);
  assert.deepEqual(list, [a, b]);
  const a2 = { ID: "f1", SHA: "a", Status: "balanced" };
  assert.deepEqual(upsertFile(list, a2), [a2, b], "by ID");
  const b2 = { ID: "f3", SHA: "b", Status: "reading" };
  assert.deepEqual(upsertFile(list, b2), [a, b2], "a re-dropped committed file, by SHA");
  assert.deepEqual(list, [a, b], "the input list is not changed");
});

test("upsertFile always appends a view without an ID", () => {
  const n = { ID: "", SHA: "", Status: "duplicate" };
  assert.equal(upsertFile(upsertFile([], n), { ...n }).length, 2);
  assert.equal(upsertFile(null, n).length, 1);
});

test("readingLine counts the rows reading out of the batch", () => {
  const row = (ID: string, Status: string) => ({ ID, Status });
  assert.deepEqual(readingLine([row("f1", "balanced")], ["f1", "f2"]), { line: "", batch: [] }, "none reading ends the batch");
  assert.deepEqual(readingLine([row("f1", "balanced"), row("f2", "reading")], ["f1", "f2"]),
    { line: "Reading 1 of 2 files…", batch: ["f1", "f2"] }, "some reading");
  assert.deepEqual(readingLine([row("f1", "reading"), row("f2", "reading")], []),
    { line: "Reading 2 of 2 files…", batch: ["f1", "f2"] }, "all reading");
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
  for (const s of ["reading", "duplicate", "unsupported", "error", "needs-account", "needs-period", "refused", "red", "balanced", "committed"])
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
  const two = [...st.Candidates, { ID: "b", Wallet: "Other card" }];
  assert.equal(headerAccount({ Status: "balanced", Statements: [{ ...st, Candidates: two }] }), "", "picked, but the select still shows");
  assert.equal(headerAccount({ Status: "committed", Statements: [{ ...st, Candidates: two }] }), "Test card (91001)", "settled");
});

// Selection works like Explorer's: order is the list order of the selectable IDs.
const order = ["a", "b", "c", "d", "e"];
const sel = (anchor: string, ...ids: string[]) => ({ ids: new Set(ids), anchor });
const plain = { ctrl: false, shift: false };

test("select: a plain click selects only that card and sets the anchor", () => {
  assert.deepEqual(select(sel("a", "a", "b"), order, "c", plain), sel("c", "c"));
  assert.deepEqual(select(none, order, "c", plain), sel("c", "c"));
});

test("select: Ctrl+click toggles one card and moves the anchor", () => {
  const on = select(sel("a", "a"), order, "c", { ctrl: true, shift: false });
  assert.deepEqual(on, sel("c", "a", "c"));
  assert.deepEqual(select(on, order, "a", { ctrl: true, shift: false }), sel("a", "c"), "off again, anchor still moves");
});

test("select: Shift+click replaces the selection with the range, either direction, keeping the anchor", () => {
  const shift = { ctrl: false, shift: true };
  assert.deepEqual(select(sel("b", "b"), order, "d", shift), sel("b", "b", "c", "d"));
  assert.deepEqual(select(sel("d", "d", "a"), order, "b", shift), sel("d", "b", "c", "d"), "backward, and a replaces");
});

test("select: Ctrl+Shift+click adds the range to the selection", () => {
  assert.deepEqual(select(sel("d", "a", "d"), order, "e", { ctrl: true, shift: true }), sel("d", "a", "d", "e"));
  assert.deepEqual(select(sel("b", "a", "b"), order, "d", { ctrl: true, shift: true }), sel("b", "a", "b", "c", "d"));
});

test("select: Shift with no usable anchor selects the clicked card and anchors there", () => {
  assert.deepEqual(select(none, order, "c", { ctrl: false, shift: true }), sel("c", "c"));
  assert.deepEqual(select(sel("gone", "gone"), order, "c", { ctrl: false, shift: true }), sel("c", "c"));
});

test("select: a click on a card that isn't in the order changes nothing", () => {
  const s = sel("a", "a");
  for (const id of ["", "zz"]) assert.deepEqual(select(s, order, id, plain), s, JSON.stringify(id));
});

test("selectAll selects every card and keeps a valid anchor", () => {
  assert.deepEqual(selectAll(sel("c", "c"), order), sel("c", ...order));
  assert.deepEqual(selectAll(none, order), sel("a", ...order));
  assert.deepEqual(selectAll(sel("c", "c"), []), none, "nothing to select");
});

test("prune drops IDs that vanished, and the anchor with them", () => {
  assert.deepEqual(prune(sel("b", "a", "b", "x"), ["a", "b"]), sel("b", "a", "b"));
  assert.deepEqual(prune(sel("x", "a", "x"), ["a", "b"]), sel("", "a"));
});

test("bulkPlan: commit takes balanced, red are counted apart, discard skips reading and committed", () => {
  const v = (ID: string, Status: string, SHA = ID + "-sha") => ({ ID, SHA, Status });
  const views = [v("a", "balanced"), v("b", "red"), v("c", "reading", ""), v("d", "committed"), v("e", "error"), v("f", "balanced"), v("g", "duplicate"), v("h", "balanced", "")];
  const plan = bulkPlan(views, new Set(["a", "b", "c", "d", "e", "f", "h", "zz"]));
  assert.deepEqual(plan.commit.map((x) => x.ID), ["a", "f"], "balanced with a SHA, in list order, g unselected, h has no SHA");
  assert.deepEqual(plan.red.map((x) => x.ID), ["b"]);
  assert.deepEqual(plan.discard.map((x) => x.ID), ["a", "b", "e", "f", "h"], "not c (reading) or d (committed)");
  assert.deepEqual(bulkPlan(views, new Set()), { commit: [], red: [], discard: [] });
  assert.deepEqual(bulkPlan([v("", "balanced")], new Set([""])), { commit: [], red: [], discard: [] }, "an empty ID matches nothing");
});

test("bulkNote says why red files are left out and why a button is off", () => {
  const f = (n: number) => Array(n).fill({ ID: "x" });
  assert.equal(bulkNote({ commit: f(2), red: f(2), discard: f(4) }), "2 red files are left out; commit them one at a time.");
  assert.equal(bulkNote({ commit: f(2), red: f(1), discard: f(3) }), "1 red file is left out; commit it one at a time.");
  assert.equal(bulkNote({ commit: f(0), red: f(2), discard: f(2) }), "2 red files are left out; commit them one at a time.", "red already explains Commit 0");
  assert.equal(bulkNote({ commit: f(0), red: f(0), discard: f(2) }), "None of these can be committed.");
  assert.equal(bulkNote({ commit: f(2), red: f(0), discard: f(0) }), "None of these can be discarded.");
  assert.equal(bulkNote({ commit: f(2), red: f(0), discard: f(2) }), "");
});

test("bulkResult sums a batch up in one sentence, with the first raw error", () => {
  assert.equal(bulkResult("Committed", 4, []), "Committed 4 files.");
  assert.equal(bulkResult("Discarded", 1, []), "Discarded 1 file.");
  assert.equal(bulkResult("Committed", 4, ["first", "second"]), "Committed 4 files. 2 failed: first");
  assert.equal(bulkResult("Committed", 0, ["only"]), "1 failed: only");
});

test("needsNewWallet: a needs-account statement with no account and no candidates", () => {
  const st = (over = {}) => ({ Index: 0, AccountID: "", Candidates: [], ...over });
  const view = (Status: string) => ({ Status });
  assert.equal(needsNewWallet(view("needs-account"), st()), true);
  assert.equal(needsNewWallet(view("needs-account"), st({ Candidates: [{ ID: "a", Wallet: "A" }] })), false, "an account to pick");
  assert.equal(needsNewWallet(view("needs-account"), st({ AccountID: "a" })), false, "already matched");
  assert.equal(needsNewWallet(view("needs-period"), st()), false, "another status");
});

test("waitingStatements lists each statement that needs a new wallet, with its file, and is empty when none does", () => {
  const st = (Index: number, over = {}) => ({ Index, AccountID: "", Candidates: [], ...over });
  const waiting = { ID: "f1", Status: "needs-account", Statements: [st(0), st(1, { AccountID: "a" }), st(2)] };
  const picking = { ID: "f2", Status: "needs-account", Statements: [st(0, { Candidates: [{ ID: "a", Wallet: "A" }] })] };
  assert.deepEqual(waitingStatements([waiting, picking]).map((w) => [w.view.ID, w.s.Index]), [["f1", 0], ["f1", 2]]);
  assert.deepEqual(waitingStatements([picking]), []);
  assert.deepEqual(waitingStatements([]), []);
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { upsertFile, canCommit, canRetry, commitLabel, statusText, needsInput, editsFromForm, commitText, headerAccount, readingLine, none, select, selectAll, prune, bulkPlan, commitNow, sameFile, bulkNote, bulkResult, needsNewWallet, waitingStatements, knownText, waitingText, folderToast, unrecognisedText, missingText, refreshFiles, planKey } from "./files-state.ts";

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
  const v = (ID: string, Status: string, SHA = ID + "-sha") => ({ ID, SHA, Status, Statements: [] });
  const views = [v("a", "balanced"), v("b", "red"), v("c", "reading", ""), v("d", "committed"), v("e", "error"), v("f", "balanced"), v("g", "duplicate"), v("h", "balanced", "")];
  const plan = bulkPlan(views, new Set(["a", "b", "c", "d", "e", "f", "h", "zz"]));
  assert.deepEqual(plan.commit.map((x) => x.ID), ["a", "f"], "balanced with a SHA, in list order, g unselected, h has no SHA");
  assert.deepEqual(plan.red.map((x) => x.ID), ["b"]);
  assert.deepEqual(plan.discard.map((x) => x.ID), ["a", "b", "e", "f", "h"], "not c (reading) or d (committed)");
  assert.deepEqual(bulkPlan(views, new Set()), { commit: [], red: [], empty: [], discard: [] });
  assert.deepEqual(bulkPlan([v("", "balanced")], new Set([""])), { commit: [], red: [], empty: [], discard: [] }, "an empty ID matches nothing");
});

test("bulkPlan puts a balanced file with an all-known statement in empty, not commit", () => {
  const st = (Rows: number, Known: number) => ({ Rows, Known });
  const v = (ID: string, Status: string, ...Statements: { Rows: number; Known: number }[]) => ({ ID, SHA: ID + "-sha", Status, Statements });
  const views = [v("a", "balanced", st(4, 4)), v("b", "balanced", st(4, 1), st(2, 2)), v("c", "balanced", st(4, 1)), v("d", "red", st(4, 4)), v("e", "balanced", st(0, 0))];
  const plan = bulkPlan(views, new Set(["a", "b", "c", "d", "e"]));
  assert.deepEqual(plan.empty.map((x) => x.ID), ["a", "b"], "any statement all known");
  assert.deepEqual(plan.commit.map((x) => x.ID), ["c", "e"], "partly known and rowless files still commit");
  assert.deepEqual(plan.red.map((x) => x.ID), ["d"], "red stays red");
  assert.deepEqual(plan.discard.map((x) => x.ID), ["a", "b", "c", "d", "e"], "empty files can still be discarded");
});

test("bulkNote says why red and empty files are left out and why a button is off", () => {
  const f = (n: number) => Array(n).fill({ ID: "x" });
  const plan = (commit: number, red: number, discard: number, empty = 0) => ({ commit: f(commit), red: f(red), empty: f(empty), discard: f(discard) });
  assert.equal(bulkNote(plan(2, 2, 4)), "2 red files are left out; commit them one at a time.");
  assert.equal(bulkNote(plan(2, 1, 3)), "1 red file is left out; commit it one at a time.");
  assert.equal(bulkNote(plan(0, 2, 2)), "2 red files are left out; commit them one at a time.", "red already explains Commit 0");
  assert.equal(bulkNote(plan(0, 0, 2)), "None of these can be committed.");
  assert.equal(bulkNote(plan(2, 0, 0)), "None of these can be discarded.");
  assert.equal(bulkNote(plan(2, 0, 2)), "");
  assert.equal(bulkNote(plan(2, 0, 3, 1)), "1 file has a statement with no new rows and is left out; commit it one at a time.");
  assert.equal(bulkNote(plan(2, 0, 4, 2)), "2 files have a statement with no new rows and are left out; commit them one at a time.");
  assert.equal(bulkNote(plan(0, 0, 2, 2)), "2 files have a statement with no new rows and are left out; commit them one at a time.", "empty already explains Commit 0");
  assert.equal(bulkNote(plan(1, 1, 3, 1)), "1 red file is left out; commit it one at a time. 1 file has a statement with no new rows and is left out; commit it one at a time.");
});

test("commitNow: a file whose rows came in with the commit before it is left out", () => {
  const v = (ID: string, Status: string, Known = 0) => ({ ID, SHA: ID + "-sha", Status, Statements: [{ Rows: 4, Known }] });
  const before = [v("a", "balanced"), v("b", "balanced"), v("c", "balanced")];
  assert.equal(commitNow(before, "b"), before[1]);
  const after = [v("a", "committed"), v("b", "balanced", 4), v("c", "refused")];
  assert.equal(commitNow(after, "b"), undefined, "all known now");
  assert.equal(commitNow(after, "c"), undefined, "refused now");
  assert.equal(commitNow(after, "gone"), undefined, "no longer listed");
});

test("sameFile matches by ID, since a reload gives a card a new object, and by object without one", () => {
  const v = (ID: string) => ({ ID });
  const local = v("");
  assert.equal(sameFile(v("a"), v("a")), true);
  assert.equal(sameFile(v("a"), v("b")), false);
  assert.equal(sameFile(local, v("")), false, "an empty ID matches nothing");
  assert.equal(sameFile(local, local), true);
});

test("bulkResult sums a batch up in one sentence, with the first raw error", () => {
  assert.equal(bulkResult("Committed", 4, []), "Committed 4 files.");
  assert.equal(bulkResult("Committed", 4, ["first", "second"]), "Committed 4 files. 2 failed: first");
  assert.equal(bulkResult("Committed", 0, ["only"]), "1 failed: only");
  assert.equal(bulkResult("Committed", 1, [], 1), "Committed 1 file. 1 was left out; its card says why.");
  assert.equal(bulkResult("Committed", 1, ["first"], 2), "Committed 1 file. 2 were left out; their cards say why. 1 failed: first");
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
});

test("knownText words the rows a wallet already has, and nothing when none or not meant", () => {
  const st = (Rows: number, Known: number, over = {}) => ({ Rows, Known, Refused: "", AccountID: "a", ...over });
  const open = { Status: "balanced" };
  assert.equal(knownText(open, st(14, 0)), "");
  assert.equal(knownText(open, st(14, 2)), "2 of 14 rows are already in this wallet.");
  assert.equal(knownText(open, st(14, 1)), "1 of 14 rows is already in this wallet.");
  assert.equal(knownText(open, st(4, 4)), "All 4 rows are already in this wallet. Committing would add an empty statement.");
  assert.equal(knownText(open, st(1, 1)), "The only row is already in this wallet. Committing would add an empty statement.");
  assert.equal(knownText({ Status: "committed" }, st(4, 4)), "", "committed");
  assert.equal(knownText(open, st(4, 4, { Refused: "Its dates overlap." })), "", "refused");
  assert.equal(knownText(open, st(4, 4, { AccountID: "" })), "", "no account");
  assert.equal(knownText(open, st(0, 0)), "", "no rows");
});

test("waitingText gives the card's reason, or nothing", () => {
  assert.equal(waitingText({ Waiting: "its dates overlap a statement already in this wallet" }), "Waiting for you: its dates overlap a statement already in this wallet.");
  assert.equal(waitingText({ Waiting: "" }), "");
});

test("folderToast counts what a look committed and left waiting", () => {
  const look = (Committed: number, Waiting: number) => ({ Committed, Waiting, Folder: { Path: "C:\\sample", Commit: true, Missing: false, Unrecognised: [] } });
  assert.equal(folderToast(look(3, 1)), "3 files committed from your folder. 1 is waiting for you.");
  assert.equal(folderToast(look(1, 2)), "1 file committed from your folder. 2 are waiting for you.");
  assert.equal(folderToast(look(3, 0)), "3 files committed from your folder.");
  assert.equal(folderToast(look(0, 1)), "1 file from your folder is waiting for you.");
  assert.equal(folderToast(look(0, 2)), "2 files from your folder are waiting for you.");
  assert.equal(folderToast(look(0, 0)), "", "only the folder lines changed");
});

test("unrecognisedText and missingText", () => {
  const folder = (Path: string, Missing: boolean) => ({ Path, Commit: true, Missing, Unrecognised: [] });
  assert.equal(unrecognisedText(1), "1 file in the statement folder wasn't recognised.");
  assert.equal(unrecognisedText(2), "2 files in the statement folder weren't recognised.");
  assert.equal(missingText(folder("C:\\sample\\statements", true)), "The statement folder can't be found: C:\\sample\\statements");
  assert.equal(missingText(folder("C:\\sample\\statements", false)), "", "found");
  assert.equal(missingText(folder("", true)), "", "no folder chosen");
});

test("refreshFiles keeps unchanged and kept cards, takes the rest from Go and drops what Go dropped", () => {
  const v = (ID: string, Known = 0) => ({ ID, SHA: ID, Status: "balanced", Known });
  const [a, b, c] = [v("a"), v("b"), v("c")];
  const local = { ID: "", SHA: "", Status: "duplicate" };
  const fresh = [{ ...a }, v("b", 3), { ...c, Known: 1 }, v("d"), local];
  const out = refreshFiles([a, b, c, local], fresh, new Set(["c"]));
  assert.equal(out[0], a, "equal view: the same object, so its card stays");
  assert.equal(out[1], fresh[1], "changed view: Go's");
  assert.equal(out[2], c, "a card in keep (typed in, or mid-commit) keeps its view");
  assert.equal(out[3], fresh[3], "a new file");
  assert.equal(out[4], local, "a view without an ID is its own");
  assert.deepEqual(refreshFiles([a, b, local], [{ ...b }], new Set()).map((x) => x.ID), ["b"], "a file left out of the list leaves");
});

test("planKey tells when the bulk bar needs rebuilding: another file, count or busy state, not the same ones again", () => {
  const f = (...ids: string[]) => ids.map((ID) => ({ ID }));
  const plan = (commit: string[], red: string[] = [], empty: string[] = [], discard = commit) => ({ commit: f(...commit), red: f(...red), empty: f(...empty), discard: f(...discard) });
  const key = planKey(plan(["a", "b"]), 2, false);
  assert.equal(planKey(plan(["a", "b"]), 2, false), key, "same files");
  assert.notEqual(planKey(plan(["a", "c"]), 2, false), key, "another file commits");
  assert.notEqual(planKey(plan(["a"], [], ["b"], ["a", "b"]), 2, false), key, "b moved to empty, same counts of discard");
  assert.notEqual(planKey(plan(["a", "b"]), 3, false), key, "selected count");
  assert.notEqual(planKey(plan(["a", "b"]), 2, true), key, "busy");
});

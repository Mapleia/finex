import { test } from "node:test";
import assert from "node:assert/strict";
import { howLabel, answer, candidateMeta, rememberByDefault, runWrite, sendRequest } from "./transfers-state.ts";

// side is an out row by default; Out is Go's word for the side, never read from Amount.
const side = (over) => ({ TxnID: 1, Wallet: "Chequing", Date: "2026-10-14", Description: "SAMPLE TRANSFER", Amount: "-500.00 CAD", Exported: false, Out: true, ...over });
const inSide = (over) => side({ Amount: "500.00", Out: false, ...over });
const question = (over) => ({
  Row: side({ TxnID: 10, Amount: "-500.00" }),
  Candidates: [inSide({ TxnID: 20, MirrorWallet: "" }), inSide({ TxnID: 21, MirrorWallet: "" })],
  SendTo: { AccountID: "", Wallet: "" },
  Note: "",
  ...over,
});

test("howLabel names the four kinds and passes others through", () => {
  assert.equal(howLabel("id"), "By id");
  assert.equal(howLabel("amount"), "By amount");
  assert.equal(howLabel("user"), "Confirmed by you");
  assert.equal(howLabel("mirror"), "Mirrored");
  assert.equal(howLabel("other"), "other");
});

test("candidateMeta shows date and wallet, and says when pairing undoes a send", () => {
  assert.equal(candidateMeta(inSide({ MirrorWallet: "" })), "2026-10-14 · Chequing");
  assert.equal(candidateMeta(inSide({ MirrorWallet: "TFSA" })), "2026-10-14 · Chequing · Sent to TFSA");
});

test("answer without a pick asks for one", () => {
  assert.deepEqual(answer(question(), null, true, "X"), { error: "Pick the row it pairs with." });
});

test("answer with a pick that is no candidate is an error", () => {
  assert.deepEqual(answer(question(), 99, false, ""), { error: "Pick the row it pairs with." });
});

test("answer send with no SendTo wallet is an error", () => {
  assert.deepEqual(answer(question(), "send", true, "X"), { error: "Pick the row it pairs with." });
});

test("answer pairs an out Row with the picked in candidate, and remembers it", () => {
  assert.deepEqual(answer(question(), 21, true, "SAMPLE TRANSFER"),
    { pair: { OutID: 10, InID: 21, RuleTxnID: 10, Pattern: "SAMPLE TRANSFER" } });
});

test("answer puts an in Row on the in side, and drops the pattern when not remembering", () => {
  const q = question({ Row: inSide({ TxnID: 10 }), Candidates: [side({ TxnID: 30, MirrorWallet: "" })] });
  assert.deepEqual(answer(q, 30, false, "ignored"), { pair: { OutID: 30, InID: 10, RuleTxnID: 0, Pattern: "" } });
});

test("answer takes the side from Out, not from the Amount text", () => {
  // An amount shown with its own sign or format must not decide the side.
  const q = question({ Row: side({ TxnID: 10, Amount: "500.00", Out: true }), Candidates: [inSide({ TxnID: 20, Amount: "-500.00" })] });
  assert.deepEqual(answer(q, 20, false, ""), { pair: { OutID: 10, InID: 20, RuleTxnID: 0, Pattern: "" } });
});

test("answer send remembers the rule only when asked", () => {
  const q = question({ SendTo: { AccountID: "tfsa", Wallet: "TFSA" } });
  assert.deepEqual(answer(q, "send", true, "SAMPLE"),
    { mirror: { TxnID: 10, AccountID: "tfsa", Remember: true, Pattern: "SAMPLE" } });
  assert.deepEqual(answer(q, "send", false, "SAMPLE"),
    { mirror: { TxnID: 10, AccountID: "tfsa", Remember: false, Pattern: "" } });
});

// recorder returns the notify functions runWrite takes, logging what they were called with.
function recorder(log) {
  return { warning: (res) => log.push(["warning", res.Warning]), error: (err) => log.push(["error", err.message]) };
}

test("runWrite reloads after a write and passes its result on", async () => {
  const log = [];
  await runWrite(async () => { log.push(["write"]); return { Warning: "The pair is saved, but pairing couldn't finish: busy." }; },
    async () => { log.push(["reload"]); }, recorder(log));
  assert.deepEqual(log, [["write"], ["warning", "The pair is saved, but pairing couldn't finish: busy."], ["reload"]]);
});

test("runWrite reloads the view, then shows the error, when the write fails", async () => {
  const log = [];
  await runWrite(async () => { throw new Error("Transaction 5 can't be sent to account X; reload."); },
    async () => { log.push(["reload"]); }, recorder(log));
  assert.deepEqual(log, [["reload"], ["error", "Transaction 5 can't be sent to account X; reload."]]);
});

test("an offer remembers by default only a row with a description", () => {
  assert.equal(rememberByDefault(side({ Description: "SAMPLE GIC" })), true);
  assert.equal(rememberByDefault(side({ Description: "  " })), false);
  assert.equal(rememberByDefault(side({ Description: "" })), false);
});

test("sendRequest carries the pattern only when remembering", () => {
  const row = side({ TxnID: 7 });
  assert.deepEqual(sendRequest(row, "gic", true, "SAMPLE"), { TxnID: 7, AccountID: "gic", Remember: true, Pattern: "SAMPLE" });
  assert.deepEqual(sendRequest(row, "gic", false, "SAMPLE"), { TxnID: 7, AccountID: "gic", Remember: false, Pattern: "" });
});

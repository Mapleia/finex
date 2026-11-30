import { test } from "node:test";
import assert from "node:assert/strict";
import { howLabel, unpairNote, answer, isOut } from "./transfers-state.ts";

const side = (over) => ({ TxnID: 1, Wallet: "Chequing", Date: "2026-10-14", Description: "SAMPLE TRANSFER", Amount: "-500.00 CAD", Exported: false, ...over });
const question = (over) => ({
  Row: side({ TxnID: 10, Amount: "-500.00" }),
  Candidates: [side({ TxnID: 20, Amount: "500.00", MirrorWallet: "" }), side({ TxnID: 21, Amount: "500.00", MirrorWallet: "" })],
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

test("isOut is the negative side", () => {
  assert.equal(isOut(side({ Amount: "-1,200.00" })), true);
  assert.equal(isOut(side({ Amount: "1,200.00" })), false);
});

test("unpairNote refuses only a mirror pair whose mirrored side is exported", () => {
  const mirrored = new Set(["TFSA"]);
  const pair = (how, inSide) => ({ ID: 1, How: how, Out: side({ Amount: "-250.00" }), In: inSide });
  const exported = side({ Wallet: "TFSA", Amount: "250.00", Exported: true });
  assert.equal(unpairNote(pair("mirror", exported), mirrored), "The mirrored row is already in Spendee, so this can't be unpaired.");
  assert.equal(unpairNote(pair("mirror", { ...exported, Exported: false }), mirrored), "");
  assert.equal(unpairNote(pair("amount", exported), mirrored), "");
  // An exported tracked side doesn't block a mirror pair.
  const out = side({ Amount: "-250.00", Exported: true });
  assert.equal(unpairNote({ ID: 1, How: "mirror", Out: out, In: { ...exported, Exported: false } }, mirrored), "");
});

test("answer without a pick asks for one", () => {
  assert.deepEqual(answer(question(), null, true, "X"), { error: "Pick the row it pairs with." });
});

test("answer with a pick that is no candidate, or a send with no wallet, is an error", () => {
  assert.deepEqual(answer(question(), 99, false, ""), { error: "Pick the row it pairs with." });
  assert.deepEqual(answer(question(), "send", false, ""), { error: "Pick the row it pairs with." });
});

test("answer pairs an out Row with the picked in candidate, and remembers it", () => {
  assert.deepEqual(answer(question(), 21, true, "SAMPLE TRANSFER"),
    { pair: { OutID: 10, InID: 21, RuleTxnID: 10, Pattern: "SAMPLE TRANSFER" } });
});

test("answer puts an in Row on the in side", () => {
  const q = question({ Row: side({ TxnID: 10, Amount: "500.00" }), Candidates: [side({ TxnID: 30, Amount: "-500.00", MirrorWallet: "" })] });
  assert.deepEqual(answer(q, 30, false, "ignored"), { pair: { OutID: 30, InID: 10, RuleTxnID: 0, Pattern: "" } });
});

test("answer send gives the mirror request", () => {
  const q = question({ SendTo: { AccountID: "tfsa", Wallet: "TFSA" } });
  assert.deepEqual(answer(q, "send", true, "SAMPLE"), { mirror: { TxnID: 10, AccountID: "tfsa", Pattern: "SAMPLE" } });
});

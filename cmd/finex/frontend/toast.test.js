import test from "node:test";
import assert from "node:assert/strict";
import { errorText } from "./toast.js";

test("errorText keeps only the message", () => {
  assert.equal(errorText("account Wallet is empty"), "account Wallet is empty");
  const e = new Error("the ledger is busy");
  assert.equal(errorText(e), "the ledger is busy");
  assert.equal(errorText("first line\n    at foo (app.js:1)"), "first line");
});

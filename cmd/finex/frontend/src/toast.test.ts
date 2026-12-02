import test from "node:test";
import assert from "node:assert/strict";
import { errorText, toastWarning } from "./toast.ts";

test("errorText keeps only the message", () => {
  assert.equal(errorText("account Wallet is empty"), "account Wallet is empty");
  const e = new Error("the ledger is busy");
  assert.equal(errorText(e), "the ledger is busy");
  assert.equal(errorText("first line\n    at foo (app.js:1)"), "first line");
});

test("toastWarning shows a view's Warning as an error toast, and nothing when it is empty", (t) => {
  const made: { className: string; textContent: string }[] = [];
  const node = () => {
    const n = { className: "", textContent: "", setAttribute() {}, append() {}, addEventListener() {}, remove() {} };
    made.push(n);
    return n;
  };
  (globalThis as any).document = { createElement: node, body: { append() {} } };
  t.mock.method(globalThis, "setTimeout", () => 0);
  toastWarning({ Warning: "" });
  assert.equal(made.length, 0);
  toastWarning({ Warning: "finex is empty, but the debug-log setting couldn't be restored: busy." });
  const texts = made.filter((n) => n.textContent.startsWith("finex is empty"));
  assert.equal(texts.length, 1);
  assert.ok(made.some((n) => n.className === "toast error-toast"));
});

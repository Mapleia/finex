import test from "node:test";
import assert from "node:assert/strict";
import { errorText, toast } from "./toast.ts";
import { FakeEl, install } from "./dev/fakedom.ts";

test("errorText keeps only the message", () => {
  assert.equal(errorText("account Wallet is empty"), "account Wallet is empty");
  const e = new Error("the ledger is busy");
  assert.equal(errorText(e), "the ledger is busy");
  assert.equal(errorText("first line\n    at foo (app.js:1)"), "first line");
});

test("a toast's time runs only while it is in front, and one that stays never times out", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  install();
  const texts = () => ((globalThis as any).document.body.children[0].children as FakeEl[]).map((b) => (b.children.find((c) => c instanceof FakeEl && c.tag === "p") as FakeEl).textContent);
  toast("old");
  t.mock.timers.tick(5000);
  toast("new");
  t.mock.timers.tick(5999);
  assert.deepEqual(texts(), ["old", "new"], "the older one waits behind");
  t.mock.timers.tick(1);
  assert.deepEqual(texts(), ["old"]);
  const close = toast("background", { stay: true });
  t.mock.timers.tick(60000);
  assert.deepEqual(texts(), ["old", "background"], "nothing leaves unseen");
  close();
  close();
  assert.deepEqual(texts(), ["old"]);
  t.mock.timers.tick(6000);
  assert.deepEqual(texts(), []);
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { initTips, resetTips, tip } from "./tips.ts";
import { FakeEl, install } from "./dev/fakedom.ts";

const flush = () => new Promise((r) => setTimeout(r));

/** setup installs the fake DOM and a GoApp whose dismissed list starts as given; calls records each Go call. */
async function setup(dismissed: string[] = []) {
  install();
  const calls: string[] = [];
  const app = {
    DismissedTips: async () => dismissed,
    DismissTip: async (id: string) => { calls.push(`dismiss ${id}`); },
    ResetTips: async () => { calls.push("reset"); },
  };
  await initTips(app as any);
  return calls;
}

/** texts is every text a node and its children hold. */
function texts(n: unknown): string[] {
  return n instanceof FakeEl ? [n.textContent, ...n.children.flatMap(texts)].filter(Boolean) : typeof n === "string" ? [n] : [];
}

test("a tip not yet dismissed shows its text inline with a Got it button", async () => {
  await setup();
  const t = tip("wallets-row-sum", "Row sum", "Rows are shown with their statement.") as unknown as FakeEl;
  assert.ok(texts(t).includes("Rows are shown with their statement."));
  assert.ok(t.find("Got it"));
  assert.equal(t.find("About Row sum"), undefined);
});

test("a dismissed tip shows its short text and a (?) button tied to a popover with the text", async () => {
  await setup(["wallets-row-sum"]);
  const t = tip("wallets-row-sum", "Row sum", "Rows are shown with their statement.") as unknown as FakeEl;
  assert.equal(t.find("Got it"), undefined);
  assert.ok(texts(t).includes("Row sum"));
  const help = t.find("About Row sum");
  assert.equal(help.textContent, "(?)");
  assert.equal(help.attrs.popovertarget, "tip-wallets-row-sum");
  const pop = t.children.find((c) => c instanceof FakeEl && c.attrs.popover !== undefined) as FakeEl;
  assert.equal((pop as any).id, "tip-wallets-row-sum");
  assert.equal(pop.textContent, "Rows are shown with their statement.");
});

test("Got it tells Go, then shows the (?) button and moves focus to it", async () => {
  const calls = await setup();
  const t = tip("settings-start-over", "Backup copy", "Empties finex after saving a backup copy.") as unknown as FakeEl;
  t.find("Got it").dispatch("click");
  await flush();
  assert.deepEqual(calls, ["dismiss settings-start-over"]);
  assert.equal(t.find("Got it"), undefined);
  assert.equal((globalThis as any).document.activeElement, t.find("About Backup copy"));
});

test("Show tips again clears the dismissals in Go and puts every tip back inline", async () => {
  const calls = await setup(["accounts-mirrored"]);
  const t = tip("accounts-mirrored", "Mirrored", "Rows come from transfers.") as unknown as FakeEl;
  assert.ok(t.find("About Mirrored"));
  await resetTips();
  assert.deepEqual(calls, ["reset"]);
  assert.ok(t.find("Got it"));
  assert.equal(t.find("About Mirrored"), undefined);
});

test("a tip given a title puts its (?) in the title once dismissed, and its note back under it on reset", async () => {
  await setup(["settings-reset-exports"]);
  const { el } = await import("./dom.ts");
  const h2 = el("h2", { text: "Export history" }) as unknown as FakeEl;
  const t = tip("settings-reset-exports", "Export history", "Forget exports.", h2 as any) as unknown as FakeEl;
  assert.ok(h2.find("About Export history"));
  assert.equal(t.find("About Export history"), undefined);
  assert.ok(!texts(t).includes("Export history"));
  await resetTips();
  assert.equal(h2.find("About Export history"), undefined);
  assert.ok(t.find("Got it"));
});

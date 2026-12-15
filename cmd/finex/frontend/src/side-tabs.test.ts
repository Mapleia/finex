import { test } from "node:test";
import assert from "node:assert/strict";
import { sideTabs } from "./side-tabs.ts";
import { FakeEl, install } from "./dev/fakedom.ts";

let n = 0;
function setup() {
  install();
  const panels = [new FakeEl("div"), new FakeEl("div"), new FakeEl("div")];
  const key = `t${n++}`;
  const tabs = ["One", "Two", "Three"].map((label, i) => ({ id: label.toLowerCase(), label, panel: panels[i] as any }));
  const t = sideTabs(key, "Things", tabs);
  const root = t.root as unknown as FakeEl;
  const list = root.children[0] as FakeEl;
  const btn = (label: string) => root.find(label);
  const visible = () => panels.map((p) => !p.hidden);
  return { t, key, tabs, root, list, btn, panels, visible, active: () => (globalThis as any).document.activeElement };
}

test("the tablist, tabs and panels carry the ARIA tab pattern, starting on the first tab", () => {
  const { list, btn, panels } = setup();
  assert.equal((list as any).role, "tablist");
  assert.equal(list.attrs["aria-orientation"], "vertical");
  assert.equal(list.attrs["aria-label"], "Things");
  for (const [i, label] of ["One", "Two", "Three"].entries()) {
    const b = btn(label) as any;
    assert.equal(b.role, "tab");
    assert.equal(b.attrs["aria-controls"], (panels[i] as any).id);
    assert.equal((panels[i] as any).role, "tabpanel");
    assert.equal(panels[i].attrs["aria-labelledby"], b.id);
  }
  assert.equal(btn("One").attrs["aria-selected"], "true");
  assert.equal(btn("Two").attrs["aria-selected"], "false");
});

test("only the selected tab's panel is visible, and only that tab is in the tab order", () => {
  const { btn, visible } = setup();
  assert.deepEqual(visible(), [true, false, false]);
  btn("Two").dispatch("click");
  assert.deepEqual(visible(), [false, true, false]);
  assert.equal(btn("Two").attrs["aria-selected"], "true");
  assert.equal(btn("One").attrs["aria-selected"], "false");
  assert.equal((btn("Two") as any).tabIndex, 0);
  assert.equal((btn("One") as any).tabIndex, -1);
});

test("Down and Up move the selection and focus, wrapping; Home and End jump; other keys do nothing", () => {
  const { list, btn, visible, active } = setup();
  list.dispatch("keydown", { key: "ArrowDown" });
  assert.deepEqual(visible(), [false, true, false]);
  assert.equal(active(), btn("Two"));
  list.dispatch("keydown", { key: "End" });
  assert.deepEqual(visible(), [false, false, true]);
  list.dispatch("keydown", { key: "ArrowDown" });
  assert.deepEqual(visible(), [true, false, false]);
  list.dispatch("keydown", { key: "ArrowUp" });
  assert.deepEqual(visible(), [false, false, true]);
  list.dispatch("keydown", { key: "Home" });
  assert.deepEqual(visible(), [true, false, false]);
  list.dispatch("keydown", { key: "a" });
  assert.deepEqual(visible(), [true, false, false]);
});

test("a tab set made again with the same key opens on the last tab picked", () => {
  const { key, tabs, btn } = setup();
  btn("Three").dispatch("click");
  const again = sideTabs(key, "Things", tabs);
  assert.equal((again.root as unknown as FakeEl).find("Three").attrs["aria-selected"], "true");
  assert.equal(tabs[2].panel.hidden, false);
  assert.equal(tabs[0].panel.hidden, true);
});

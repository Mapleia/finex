import { test } from "node:test";
import assert from "node:assert/strict";
import { confirmBox } from "./confirm.ts";

// FakeEl is just enough of an element for dom.ts's el and confirmBox.
class FakeEl {
  hidden = false;
  textContent = "";
  children: unknown[] = [];
  attrs: Record<string, string> = {};
  listeners: Record<string, ((e: unknown) => void)[]> = {};
  tag: string;
  constructor(tag: string) { this.tag = tag; }
  append(...c: unknown[]) { this.children.push(...c); }
  setAttribute(k: string, v: string) { this.attrs[k] = v; }
  addEventListener(t: string, f: (e: unknown) => void) { (this.listeners[t] ??= []).push(f); }
  dispatch(t: string, e: unknown = {}) { for (const f of this.listeners[t] ?? []) f(e); }
  focus() { (globalThis as any).document.activeElement = this; }
  find(text: string): FakeEl {
    const hit = (n: any): FakeEl | undefined => n instanceof FakeEl
      ? (n.tag === "button" && n.textContent === text ? n : n.children.map(hit).find(Boolean))
      : undefined;
    return hit(this)!;
  }
}

function setup(over: Record<string, unknown> = {}) {
  (globalThis as any).document = { createElement: (tag: string) => new FakeEl(tag), activeElement: null };
  const opener = new FakeEl("button");
  const confirmed: string[] = [];
  const c = confirmBox({ label: "Unpair X", opener: opener as any, body: ["Sure?"], action: "Unpair",
    onConfirm: () => confirmed.push("go"), ...over });
  return { c, opener, box: c.box as unknown as FakeEl, confirmed, active: () => (globalThis as any).document.activeElement };
}

test("a confirm starts closed, and open shows it with focus on Cancel", () => {
  const { c, opener, box, active } = setup();
  assert.equal(box.hidden, true);
  assert.equal(opener.attrs["aria-expanded"], "false");
  c.open();
  assert.equal(box.hidden, false);
  assert.equal(opener.attrs["aria-expanded"], "true");
  assert.equal(active(), box.find("Cancel"));
  assert.equal(box.attrs["aria-label"], "Unpair X");
});

test("Cancel closes the confirm and gives focus back to the opener", () => {
  const { c, opener, box, active, confirmed } = setup();
  c.open();
  box.find("Cancel").dispatch("click");
  assert.equal(box.hidden, true);
  assert.equal(active(), opener);
  assert.deepEqual(confirmed, []);
});

test("Escape closes the confirm and gives focus back to the opener; other keys don't", () => {
  const { c, opener, box, active } = setup();
  c.open();
  box.dispatch("keydown", { key: "Enter" });
  assert.equal(box.hidden, false);
  box.dispatch("keydown", { key: "Escape" });
  assert.equal(box.hidden, true);
  assert.equal(active(), opener);
});

test("the confirming button runs onConfirm and leaves closing to it", () => {
  const { c, box, confirmed } = setup();
  c.open();
  box.find("Unpair").dispatch("click");
  assert.deepEqual(confirmed, ["go"]);
  assert.equal(box.hidden, false);
});

test("hideOpener hides the opener while open, and close(false) leaves focus alone", () => {
  const { c, opener, box, active } = setup({ hideOpener: true });
  c.open();
  assert.equal(opener.hidden, true);
  const before = active();
  c.close(false);
  assert.equal(opener.hidden, false);
  assert.equal(box.hidden, true);
  assert.equal(active(), before);
});

test("a host is shown and hidden in place of the box", () => {
  const host = new FakeEl("tr");
  const { c, box } = setup({ host });
  assert.equal(host.hidden, true);
  c.open();
  assert.equal(host.hidden, false);
  assert.equal(box.hidden, false); // the box itself is never hidden
  c.close();
  assert.equal(host.hidden, true);
});

// A fake DOM for page tests: just enough of an element for dom.ts's el and the
// widgets built on it (confirm.ts, chips.ts). install() puts it on globalThis.

/** FakeEl stands in for an HTMLElement. */
export class FakeEl {
  hidden = false;
  textContent = "";
  value = "";
  children: unknown[] = [];
  attrs: Record<string, string> = {};
  listeners: Record<string, ((e: unknown) => void)[]> = {};
  tag: string;
  constructor(tag: string) { this.tag = tag; }
  #parent?: FakeEl;
  append(...c: unknown[]) {
    this.children.push(...c);
    for (const x of c) if (x instanceof FakeEl) x.#parent = this;
  }
  remove() { if (this.#parent) this.#parent.children = this.#parent.children.filter((x) => x !== this); }
  get lastElementChild() { return this.children.findLast((x) => x instanceof FakeEl) ?? null; }
  replaceChildren(...c: unknown[]) { this.children = c; }
  setAttribute(k: string, v: string) { this.attrs[k] = v; }
  removeAttribute(k: string) { delete this.attrs[k]; }
  addEventListener(t: string, f: (e: unknown) => void) { (this.listeners[t] ??= []).push(f); }
  dispatch(t: string, e: unknown = {}) { for (const f of this.listeners[t] ?? []) f({ preventDefault() {}, target: this, ...(e as object) }); }
  focus() { (globalThis as any).document.activeElement = this; }
  /** find is the first button under this one whose text or aria-label is label. */
  find(label: string): FakeEl {
    const hit = (n: any): FakeEl | undefined => n instanceof FakeEl
      ? (n.tag === "button" && (n.textContent === label || n.attrs["aria-label"] === label) ? n : n.children.map(hit).find(Boolean))
      : undefined;
    return hit(this)!;
  }
}

/** FakeDialog stands in for a <dialog>: showModal and close flip open, and close fires "close" as the browser does, also for Escape. */
export class FakeDialog extends FakeEl {
  open = false;
  constructor() { super("dialog"); }
  showModal() { this.open = true; }
  close() { if (this.open) { this.open = false; this.dispatch("close"); } }
}

/** install sets globalThis.document to a fake whose createElement makes FakeEls (FakeDialogs for dialog). */
export function install() {
  (globalThis as any).document = { createElement: (tag: string) => (tag === "dialog" ? new FakeDialog() : new FakeEl(tag)), activeElement: null, body: new FakeEl("body") };
}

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
  append(...c: unknown[]) { this.children.push(...c); }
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

/** install sets globalThis.document to a fake whose createElement makes FakeEls. */
export function install() {
  (globalThis as any).document = { createElement: (tag: string) => new FakeEl(tag), activeElement: null };
}

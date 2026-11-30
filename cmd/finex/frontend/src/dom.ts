// Small helpers the page modules share. Text goes in via textContent only.

// el makes an element, assigns props to it and appends the children
// (strings become text nodes). setup.ts has its own richer el.
export function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: Partial<HTMLElementTagNameMap[K]> = {}, ...children: (Node | string)[]): HTMLElementTagNameMap[K] {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  return node;
}

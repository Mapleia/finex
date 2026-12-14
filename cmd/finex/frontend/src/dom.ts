// Small helpers the page modules share. Text goes in via textContent only.

/** el's props: element properties, plus "text" (the text content) and "aria-*" attributes. Text is never passed as textContent. */
type Props<K extends keyof HTMLElementTagNameMap> = Partial<Omit<HTMLElementTagNameMap[K], "textContent">> & {
  text?: string;
  [attr: `aria-${string}`]: string;
};

// el makes an element, applies props to it and appends the children (strings
// become text nodes).
export function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: Props<K> = {}, ...children: (Node | string)[]): HTMLElementTagNameMap[K] {
  const { text, ...rest } = props;
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(rest)) {
    if (k.startsWith("aria-")) node.setAttribute(k, v as string);
    else Object.assign(node, { [k]: v });
  }
  if (text !== undefined) node.textContent = text;
  node.append(...children);
  return node;
}

// headRow is a table head with one th per column; Amount is right-aligned.
export function headRow(cols: string[]) {
  return el("thead", {}, el("tr", {}, ...cols.map((t) => el("th", { text: t, className: t === "Amount" ? "num" : "" }))));
}

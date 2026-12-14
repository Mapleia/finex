// Text fields with the app's own suggestion list (an ARIA combobox): a chip
// field for labels, where typed text becomes chips and a near repeat of a
// known label asks first, and a single-value pick field for the category.
// Text goes in via textContent only.
import { resolveLabel, suggest } from "./categorize-state.ts";
import { recent } from "./recent.ts";
import { el } from "./dom.ts";

// suggestions makes input a combobox over the options rank() returns, shown
// in listbox. pick runs on a click; the caller handles Enter with active().
function suggestions(input: HTMLInputElement, listID: string, rank: () => string[], pick: (o: string) => void) {
  let options: string[] = [], active = -1;
  input.setAttribute("role", "combobox");
  input.setAttribute("aria-autocomplete", "list");
  input.setAttribute("aria-controls", listID);
  input.setAttribute("aria-expanded", "false");
  const listbox = el("ul", { id: listID, className: "chip-options", hidden: true });
  listbox.setAttribute("role", "listbox");

  function close() {
    options = [];
    active = -1;
    listbox.hidden = true;
    listbox.replaceChildren();
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-activedescendant");
  }

  function render() {
    options = rank();
    if (options.length === 0) return close();
    if (active >= options.length) active = options.length - 1;
    listbox.replaceChildren(...options.map((o, i) => {
      const li = el("li", { id: `${listID}-${i}`, text: o });
      li.setAttribute("role", "option");
      li.setAttribute("aria-selected", String(i === active));
      li.addEventListener("mousedown", (e) => e.preventDefault()); // keep focus in the input
      li.addEventListener("click", () => pick(o));
      return li;
    }));
    listbox.hidden = false;
    input.setAttribute("aria-expanded", "true");
    if (active >= 0) input.setAttribute("aria-activedescendant", `${listID}-${active}`);
    else input.removeAttribute("aria-activedescendant");
  }

  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (listbox.hidden) render();
      if (!options.length) return;
      e.preventDefault();
      active = (active + (e.key === "ArrowDown" ? 1 : -1) + options.length) % options.length;
      render();
    } else if (e.key === "Escape") {
      close();
    }
  });
  input.addEventListener("blur", close);

  return {
    listbox, close,
    // refresh re-ranks after typing, with nothing highlighted.
    refresh: () => { active = -1; render(); },
    // active is the highlighted option, if any.
    active: (): string | undefined => (active >= 0 ? options[active] : undefined),
  };
}

// clearButton is the × that empties a field in one click; the field then
// reopens its suggestions, since focus never left it. CSS shows the × only
// while the field holds something (see .chip-clear in styles.css).
function clearButton(what: string, onClear: () => void): HTMLButtonElement {
  const b = el("button", { type: "button", className: "chip-clear", text: "×" });
  b.setAttribute("aria-label", `Clear ${what}`);
  b.addEventListener("mousedown", (e) => e.preventDefault()); // keep focus in the input
  b.addEventListener("click", onClear);
  return b;
}

/** What pickField needs: the input id, what it holds (for "Clear <label>"), the choices and a change hook. */
export interface PickOptions {
  id: string;
  label: string;
  rank: (text: string) => string[];
  onChange: () => void;
}

// pickField is one text value with the same box and suggestion list as the
// chip field. Focus or a click opens the list; picking fills the input.
export function pickField({ id, label, rank, onChange }: PickOptions) {
  const input = el("input", { type: "text", id, autocomplete: "off", placeholder: `Pick a ${label}` });
  const clear = clearButton(label, () => { input.value = ""; onChange(); input.focus(); s.refresh(); });
  const box = el("div", { className: "chip-box" }, input, clear);
  const pick = (o: string) => { input.value = o; s.close(); onChange(); };
  const s = suggestions(input, `${id}-list`, () => rank(input.value), pick);
  const root = el("div", { className: "chip-field" }, box, s.listbox);
  box.addEventListener("click", () => input.focus());
  input.addEventListener("focus", s.refresh);
  input.addEventListener("input", () => { s.refresh(); onChange(); });
  input.addEventListener("keydown", (e) => {
    const o = e.key === "Enter" ? s.active() : undefined;
    if (o !== undefined) { e.preventDefault(); pick(o); }
  });
  return { root, input };
}

/** What chipField needs: the input id, the known labels and a change hook. */
export interface ChipOptions {
  id: string;
  known: () => string[];
  onChange: () => void;
}

// chipField builds the field. known() returns the labels used before;
// onChange runs whenever the chips change.
export function chipField({ id, known, onChange }: ChipOptions) {
  let chips: string[] = [];
  const input = el("input", { type: "text", id, autocomplete: "off", placeholder: "Type a label, then Enter or a comma" });
  const list = el("ul", { className: "chip-chips" });
  const clear = clearButton("labels", () => { reset(); onChange(); input.focus(); s.refresh(); });
  const box = el("div", { className: "chip-box" }, list, input, clear);
  const s = suggestions(input, `${id}-list`, () => suggest(input.value, known(), chips, recent("labels")), (o) => commit(o));
  const close = s.close;
  const ask = el("div", { className: "chip-ask", hidden: true });
  const root = el("div", { className: "chip-field" }, box, s.listbox, ask);

  box.addEventListener("click", (e) => { if (e.target === box || e.target === list) input.focus(); });
  input.addEventListener("focus", s.refresh); // a click in shows the labels, most recently used first

  function renderChips() {
    list.replaceChildren(...chips.map((c) => {
      const x = el("button", { type: "button", text: "×" });
      x.setAttribute("aria-label", `Remove label ${c}`);
      x.addEventListener("click", () => { chips = chips.filter((v) => v !== c); renderChips(); onChange(); input.focus(); });
      return el("li", { className: "chip" }, el("span", { text: c }), x);
    }));
  }

  // reset drops every chip, the typed text and any open question.
  function reset() {
    chips = [];
    input.value = "";
    ask.hidden = true;
    close();
    renderChips();
  }

  function add(label: string) {
    if (!chips.some((c) => c.toLowerCase() === label.toLowerCase())) chips = [...chips, label];
    input.value = "";
    ask.hidden = true;
    close();
    renderChips();
    onChange();
  }

  // commit turns text into a chip, or asks first when it nearly repeats a known label.
  function commit(text: string) {
    const r = resolveLabel(text, known(), chips);
    if (r.kind === "skip") { input.value = ""; close(); return; }
    if (r.kind === "add") return add(r.label);
    close();
    const use = el("button", { type: "button", text: "Use" });
    const keep = el("button", { type: "button", text: "Keep mine" });
    use.addEventListener("click", () => { add(r.suggest); input.focus(); });
    keep.addEventListener("click", () => { add(r.label); input.focus(); });
    ask.replaceChildren(el("span", { text: `Use "${r.suggest}"?` }), use, keep);
    ask.hidden = false;
  }

  input.addEventListener("input", () => {
    if (input.value.includes(",")) {
      const parts = input.value.split(",");
      input.value = parts.pop() ?? "";
      for (const p of parts) commit(p);
      if (!ask.hidden) return;
    }
    ask.hidden = true;
    s.refresh();
    onChange();
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      commit(s.active() ?? input.value);
    } else if (e.key === "Backspace" && input.value === "" && chips.length) {
      chips = chips.slice(0, -1);
      renderChips();
      onChange();
    }
  });

  return {
    root,
    input,
    values: () => [...chips],
    // set replaces the chips, e.g. with a row's current labels.
    set: (labels: string[]) => { chips = [...labels]; renderChips(); },
    // withTyped is the chips plus any text not yet turned into one.
    withTyped: () => {
      const r = resolveLabel(input.value, known(), chips);
      return r.kind === "skip" ? [...chips] : [...chips, r.label];
    },
    // clear removes every chip and any typed text.
    clear: () => { reset(); onChange(); },
    // flush turns leftover text into a chip as typed, closing any open question.
    flush: () => {
      const r = resolveLabel(input.value, known(), chips);
      if (r.kind !== "skip") return add(r.label);
      input.value = "";
      ask.hidden = true;
      close();
    },
  };
}

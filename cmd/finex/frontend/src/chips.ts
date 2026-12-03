// A chip field for labels: typed text becomes chips, with a suggestion list
// (an ARIA combobox) and a prompt when a label nearly repeats a known one.
// Text goes in via textContent only.
import { rankSuggestions, resolveLabel } from "./categorize-state.ts";
import { el } from "./dom.ts";

/** What chipField needs: the input id, the known labels and a change hook. */
export interface ChipOptions {
  id: string;
  known: () => string[];
  onChange: () => void;
}

// chipField builds the field. known() returns the labels used before;
// onChange runs whenever the chips change.
export function chipField({ id, known, onChange }: ChipOptions) {
  let chips: string[] = [], options: string[] = [], active = -1;
  const listID = `${id}-list`;
  const input = el("input", { type: "text", id, autocomplete: "off", placeholder: "Type a label, then Enter or a comma" });
  input.setAttribute("role", "combobox");
  input.setAttribute("aria-autocomplete", "list");
  input.setAttribute("aria-controls", listID);
  input.setAttribute("aria-expanded", "false");
  const list = el("ul", { className: "chip-chips" });
  const box = el("div", { className: "chip-box" }, list, input);
  const listbox = el("ul", { id: listID, className: "chip-options", hidden: true });
  listbox.setAttribute("role", "listbox");
  const ask = el("div", { className: "chip-ask", hidden: true });
  const root = el("div", { className: "chip-field" }, box, listbox, ask);

  box.addEventListener("click", (e) => { if (e.target === box || e.target === list) input.focus(); });

  function renderChips() {
    list.replaceChildren(...chips.map((c) => {
      const x = el("button", { type: "button", text: "×" });
      x.setAttribute("aria-label", `Remove label ${c}`);
      x.addEventListener("click", () => { chips = chips.filter((v) => v !== c); renderChips(); onChange(); input.focus(); });
      return el("li", { className: "chip" }, el("span", { text: c }), x);
    }));
  }

  function close() {
    options = [];
    active = -1;
    listbox.hidden = true;
    listbox.replaceChildren();
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-activedescendant");
  }

  function renderOptions() {
    options = rankSuggestions(input.value, known(), chips);
    if (options.length === 0) return close();
    if (active >= options.length) active = options.length - 1;
    listbox.replaceChildren(...options.map((o, i) => {
      const li = el("li", { id: `${listID}-${i}`, text: o });
      li.setAttribute("role", "option");
      li.setAttribute("aria-selected", String(i === active));
      li.addEventListener("mousedown", (e) => e.preventDefault()); // keep focus in the input
      li.addEventListener("click", () => commit(o));
      return li;
    }));
    listbox.hidden = false;
    input.setAttribute("aria-expanded", "true");
    if (active >= 0) input.setAttribute("aria-activedescendant", `${listID}-${active}`);
    else input.removeAttribute("aria-activedescendant");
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
    active = -1;
    renderOptions();
    onChange();
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (listbox.hidden) renderOptions();
      if (!options.length) return;
      e.preventDefault();
      active = (active + (e.key === "ArrowDown" ? 1 : -1) + options.length) % options.length;
      renderOptions();
    } else if (e.key === "Enter") {
      e.preventDefault();
      commit(active >= 0 ? options[active] : input.value);
    } else if (e.key === "Escape") {
      close();
    } else if (e.key === "Backspace" && input.value === "" && chips.length) {
      chips = chips.slice(0, -1);
      renderChips();
      onChange();
    }
  });
  input.addEventListener("blur", () => close());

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
    clear: () => {
      chips = [];
      input.value = "";
      ask.hidden = true;
      close();
      renderChips();
      onChange();
    },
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

// Vertical tabs: a column of tab buttons beside one visible panel, the ARIA tab
// pattern with a roving tabindex. Styles are .side-tabs in styles.css.
import { el } from "./dom.ts";

/** SideTab is one tab: its button text and the panel it shows. */
export interface SideTab {
  id: string;
  label: string;
  panel: HTMLElement;
}

// last remembers each tab set's chosen tab while the app runs; nothing is stored.
const last = new Map<string, string>();

/** sideTabs builds a tab set. key names it (ids and the remembered tab); label names the tablist. */
export function sideTabs(key: string, label: string, tabs: SideTab[]): { root: HTMLElement; select(id: string): void } {
  const buttons = tabs.map((t) => el("button", { type: "button", id: `${key}-tab-${t.id}`, text: t.label, role: "tab", "aria-controls": `${key}-panel-${t.id}` }));
  tabs.forEach((t, i) => {
    t.panel.id = `${key}-panel-${t.id}`;
    t.panel.role = "tabpanel";
    t.panel.setAttribute("aria-labelledby", buttons[i].id);
  });
  const list = el("div", { className: "side-tabs-list", role: "tablist", "aria-orientation": "vertical", "aria-label": label }, ...buttons);
  const root = el("div", { className: "side-tabs" }, list, el("div", { className: "side-tabs-panels" }, ...tabs.map((t) => t.panel)));
  const pick = (i: number) => {
    last.set(key, tabs[i].id);
    tabs.forEach((t, j) => {
      t.panel.hidden = j !== i;
      buttons[j].setAttribute("aria-selected", String(j === i));
      buttons[j].tabIndex = j === i ? 0 : -1;
    });
  };
  const index = () => buttons.findIndex((b) => b.tabIndex === 0);
  buttons.forEach((b, i) => b.addEventListener("click", () => pick(i)));
  list.addEventListener("keydown", (e) => {
    const k = (e as KeyboardEvent).key;
    const to = k === "Home" ? 0 : k === "End" ? tabs.length - 1
      : k === "ArrowDown" || k === "ArrowRight" ? (index() + 1) % tabs.length
      : k === "ArrowUp" || k === "ArrowLeft" ? (index() + tabs.length - 1) % tabs.length : -1;
    if (to < 0) return;
    e.preventDefault();
    pick(to);
    buttons[to].focus();
  });
  pick(Math.max(0, tabs.findIndex((t) => t.id === last.get(key))));
  return { root, select: (id) => pick(Math.max(0, tabs.findIndex((t) => t.id === id))) };
}

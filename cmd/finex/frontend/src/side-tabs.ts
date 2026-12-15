// Tabs: a column of tab buttons beside one visible panel (or a row above it, when
// horizontal), the ARIA tab pattern with a roving tabindex. Styles are .side-tabs
// in styles.css.
import { el } from "./dom.ts";

/** SideTab is one tab: its button text and the panel it shows. mark, when set, adds a "!" to the button and names it for screen readers. */
export interface SideTab {
  id: string;
  label: string;
  panel: HTMLElement;
  mark?: string;
}

/**
 * SideTabsOptions: horizontal lays the tabs in a row moved by Left and Right
 * only; initial is the tab to open on instead of the remembered one; onPick runs
 * with the id of every tab picked, the first one included.
 */
export interface SideTabsOptions {
  horizontal?: boolean;
  initial?: string;
  onPick?: (id: string) => void;
}

// last remembers each tab set's chosen tab while the app runs; nothing is stored.
const last = new Map<string, string>();

/** lastTab is the tab last picked in the set named key, if any. */
export const lastTab = (key: string): string | undefined => last.get(key);

/** sideTabs builds a tab set. key names it (ids and the remembered tab); label names the tablist. */
export function sideTabs(key: string, label: string, tabs: SideTab[], opts: SideTabsOptions = {}): { root: HTMLElement; select(id: string): void } {
  const buttons = tabs.map((t) => el("button", {
    type: "button", id: `${key}-tab-${t.id}`, text: t.label, role: "tab", "aria-controls": `${key}-panel-${t.id}`,
    ...(t.mark ? { "aria-label": `${t.label}, ${t.mark}` } : {}),
  }, ...(t.mark ? [el("span", { className: "side-tab-mark", "aria-hidden": "true", text: "!" })] : [])));
  tabs.forEach((t, i) => {
    t.panel.id = `${key}-panel-${t.id}`;
    t.panel.role = "tabpanel";
    t.panel.setAttribute("aria-labelledby", buttons[i].id);
  });
  const list = el("div", { className: "side-tabs-list", role: "tablist", "aria-orientation": opts.horizontal ? "horizontal" : "vertical", "aria-label": label }, ...buttons);
  const root = el("div", { className: opts.horizontal ? "side-tabs side-tabs-row" : "side-tabs" }, list, el("div", { className: "side-tabs-panels" }, ...tabs.map((t) => t.panel)));
  const pick = (i: number) => {
    last.set(key, tabs[i].id);
    tabs.forEach((t, j) => {
      t.panel.hidden = j !== i;
      buttons[j].setAttribute("aria-selected", String(j === i));
      buttons[j].tabIndex = j === i ? 0 : -1;
    });
    opts.onPick?.(tabs[i].id);
  };
  const index = () => buttons.findIndex((b) => b.tabIndex === 0);
  buttons.forEach((b, i) => b.addEventListener("click", () => pick(i)));
  list.addEventListener("keydown", (e) => {
    const k = (e as KeyboardEvent).key;
    const to = k === "Home" ? 0 : k === "End" ? tabs.length - 1
      : k === "ArrowRight" || (k === "ArrowDown" && !opts.horizontal) ? (index() + 1) % tabs.length
      : k === "ArrowLeft" || (k === "ArrowUp" && !opts.horizontal) ? (index() + tabs.length - 1) % tabs.length : -1;
    if (to < 0) return;
    e.preventDefault();
    pick(to);
    buttons[to].focus();
  });
  pick(Math.max(0, tabs.findIndex((t) => t.id === (opts.initial ?? last.get(key)))));
  return { root, select: (id) => pick(Math.max(0, tabs.findIndex((t) => t.id === id))) };
}

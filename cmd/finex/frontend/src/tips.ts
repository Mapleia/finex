// Tips: an explanation that never changes. It shows inline, in a box with a
// Got it button, until the user dismisses it; then it is a short label with a
// (?) button that opens the same text in a native popover (Escape, light dismiss
// and focus return come from the browser). Dismissals are kept by Go, which
// refuses IDs it doesn't list (internal/appcore/tips.go).
import { el } from "./dom.ts";
import { toastError } from "./toast.ts";
import type { GoApp } from "./api.d.ts";

let App: GoApp;
const dismissed = new Set<string>();
const live = new Set<{ root: HTMLElement; draw: () => void }>();

/** initTips reads the dismissed IDs from Go; call it before any screen builds a tip. */
export async function initTips(app: GoApp) {
  App = app;
  dismissed.clear();
  live.clear();
  try {
    for (const id of await App.DismissedTips()) dismissed.add(id);
  } catch (err) {
    toastError(err); // every tip then shows inline
  }
}

/** resetTips makes every tip show inline again. It rejects with Go's error and changes nothing then. */
export async function resetTips() {
  await App.ResetTips();
  dismissed.clear();
  for (const t of live) {
    if (t.root.isConnected === false) live.delete(t); // its screen drew something new
    else t.draw();
  }
}

/**
 * tip is the explanation text for topic short, kept apart from other tips by id (one of Go's tipIDs).
 * Given a title (a section heading), a dismissed tip puts its (?) in the title instead of a short label.
 */
export function tip(id: string, short: string, text: string, title?: HTMLElement): HTMLElement {
  const popId = `tip-${id}`;
  const root = el("div", { className: "tip hint" });
  const slot = el("span"); // the (?) in the title, empty while the note shows
  title?.append(slot);
  const draw = (focusHelp = false) => {
    slot.replaceChildren();
    if (!dismissed.has(id)) {
      const gotIt = el("button", { type: "button", text: "Got it" });
      gotIt.addEventListener("click", async () => {
        try {
          await App.DismissTip(id);
        } catch (err) {
          toastError(err);
          return;
        }
        dismissed.add(id);
        draw(true);
      });
      root.replaceChildren(el("div", { className: "tip-note" }, el("p", { id: popId, text }), gotIt));
      return;
    }
    const pop = el("div", { id: popId, className: "tip-pop", text });
    pop.setAttribute("popover", "auto");
    const help = el("button", { type: "button", className: "tip-help", text: "(?)", "aria-label": `About ${short}` });
    help.setAttribute("popovertarget", popId);
    // A keyboard user landing on the button sees the text at once; a mouse click leaves it to the button.
    help.addEventListener("focus", () => {
      if (help.matches(":focus-visible") && !pop.matches(":popover-open")) pop.showPopover();
    });
    if (title) {
      slot.replaceChildren(" ", help, pop);
      root.replaceChildren();
    } else {
      root.replaceChildren(el("span", { text: short }), " ", help, pop);
    }
    if (focusHelp) help.focus();
  };
  live.add({ root, draw: () => draw() });
  draw();
  return root;
}

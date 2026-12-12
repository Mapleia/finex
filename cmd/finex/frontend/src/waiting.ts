// A statement that waits for an account no existing one fits, with the button
// that starts a new wallet from it. Files and Wallets both draw it.
import { el } from "./dom.ts";
import { waitingStatements } from "./files-state.ts";
import type { FileView, StatementView } from "./models.d.ts";

/** Starts a new wallet from statement index of the pending file view. */
export type NewWallet = (view: FileView, index: number) => void;

/** waitingStatement is the hint and the New wallet button for statement s of view. */
export function waitingStatement(view: FileView, s: StatementView, onNew: () => void): HTMLElement {
  const label = `New wallet from this statement, ${view.Name}${view.Statements.length > 1 ? `, statement ${s.Index + 1}` : ""}`;
  return el("div", { className: "waiting" },
    el("p", { className: "hint", text: "No account fits this statement." }),
    el("button", { type: "button", text: "New wallet from this statement", "aria-label": label, onclick: onNew }));
}

/** paintWaiting fills box with the statements in views that wait for an account; box is hidden when none does. */
export function paintWaiting(box: HTMLElement, views: FileView[], onNew: NewWallet) {
  const items = waitingStatements(views).map(({ view, s }) => {
    const what = [s.Account && `Account ${s.Account}`, s.From && `${s.From} to ${s.To}`].filter(Boolean).join(" · ");
    return el("li", {}, el("strong", { className: "name", text: view.Name }), el("span", { className: "hint", text: ` ${what}` }),
      waitingStatement(view, s, () => onNew(view, s.Index)));
  });
  box.hidden = items.length === 0;
  box.replaceChildren(...(items.length ? [el("h2", { id: "waiting-title", text: "Statements waiting for an account" }), el("ul", {}, ...items)] : []));
}

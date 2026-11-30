// The in-page confirm every screen uses before something it can't undo. It
// starts hidden. The caller calls open from the control that asked; open puts
// focus on Cancel. Cancel and Escape close it and give focus back to that control.
import { el } from "./dom.ts";

export interface ConfirmOptions {
  /** label names the box for screen readers. */
  label: string;
  /** opener is the control that asks; it gets focus back when the box closes. */
  opener: HTMLElement;
  /** body is the question: the nodes above the buttons. */
  body: (Node | string)[];
  /** action is the confirming button's text. */
  action: string;
  /** onConfirm runs when the confirming button is pressed; it closes the box if it should. */
  onConfirm: () => void;
  /** className is the box's class; default "confirm-box". */
  className?: string;
  /** host is the element shown and hidden when it isn't the box itself, such as a table row. */
  host?: HTMLElement;
  /** hideOpener hides the opener while the box is open. */
  hideOpener?: boolean;
}

export interface Confirm {
  /** box holds the question and buttons; put it in the page, or in host. */
  box: HTMLElement;
  open(): void;
  /** close hides the box and, unless refocus is false, focuses the opener. */
  close(refocus?: boolean): void;
}

/** confirmBox builds a hidden confirm; see ConfirmOptions. */
export function confirmBox(o: ConfirmOptions): Confirm {
  const host = (): HTMLElement => o.host ?? box;
  const go = el("button", { type: "button", className: "primary", text: o.action });
  const cancel = el("button", { type: "button", text: "Cancel" });
  const box = el("div", { className: o.className ?? "confirm-box", role: "group", "aria-label": o.label },
    ...o.body, el("div", { className: "buttons" }, go, cancel));
  host().hidden = true;
  const set = (open: boolean) => {
    host().hidden = !open;
    if (o.hideOpener) o.opener.hidden = open;
    o.opener.setAttribute("aria-expanded", String(open));
  };
  const close = (refocus = true) => {
    set(false);
    if (refocus) o.opener.focus();
  };
  const open = () => {
    set(true);
    cancel.focus();
  };
  set(false);
  go.addEventListener("click", o.onConfirm);
  cancel.addEventListener("click", () => close());
  box.addEventListener("keydown", (e) => { if ((e as KeyboardEvent).key === "Escape") close(); });
  return { box, open, close };
}

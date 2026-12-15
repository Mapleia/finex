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
  /** host is the element shown and hidden when it isn't the box itself, such as a table row. */
  host?: HTMLElement;
  /** hideOpener hides the opener while the box is open. */
  hideOpener?: boolean;
  /** cancel is the dismissing button's text; default "Cancel". */
  cancel?: string;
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
  const cancel = el("button", { type: "button", text: o.cancel ?? "Cancel" });
  const box = el("div", { className: "confirm-box", role: "group", "aria-label": o.label },
    ...o.body, el("div", { className: "buttons" }, go, cancel));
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

let dialogs = 0;

export interface ConfirmDialog {
  /** dialog is the modal window; put it in the page. */
  dialog: HTMLDialogElement;
  /** open shows the dialog modally with focus on Cancel. */
  open(): void;
  /** close shuts the dialog and, unless refocus is false, focuses the opener. */
  close(refocus?: boolean): void;
}

// modal builds a titled <dialog> holding body and buttons. Opening focuses first; closing,
// by Escape or close(), focuses the opener.
function modal(o: { label: string; opener: HTMLElement; body: (Node | string)[]; buttons: HTMLElement[]; first: HTMLElement; className?: string }): ConfirmDialog {
  const title = el("h2", { id: `confirm-dialog-${++dialogs}`, text: o.label });
  const dialog = el("dialog", { className: o.className ?? "dialog", "aria-labelledby": title.id },
    title, ...o.body, el("div", { className: "buttons" }, ...o.buttons));
  let refocus = true;
  // The browser fires close for Escape and for close(), so focus returns here for both.
  dialog.addEventListener("close", () => {
    if (refocus) o.opener.focus();
    refocus = true;
  });
  return {
    dialog,
    open() {
      refocus = true; // a close(false) on a closed dialog fires no close event to reset it
      dialog.showModal();
      o.first.focus();
    },
    close(r = true) {
      refocus = r;
      dialog.close();
    },
  };
}

/** confirmDialog builds a modal for a destructive action: label is its title, the confirm
 *  button is red, and Cancel has focus first. Escape and Cancel close it and focus returns
 *  to the opener. host and hideOpener don't apply. */
export function confirmDialog(o: Omit<ConfirmOptions, "host" | "hideOpener">): ConfirmDialog {
  const go = el("button", { type: "button", className: "danger", text: o.action });
  const cancel = el("button", { type: "button", text: o.cancel ?? "Cancel" });
  const d = modal({ ...o, buttons: [go, cancel], first: cancel });
  go.addEventListener("click", o.onConfirm);
  cancel.addEventListener("click", () => d.dialog.close());
  return d;
}

/** infoDialog builds a wide modal that only shows body, which scrolls when long: label is its
 *  title and Close, which has focus first, is its only button. Escape and Close close it and
 *  focus returns to the opener. */
export function infoDialog(o: { label: string; opener: HTMLElement; body: (Node | string)[] }): ConfirmDialog {
  const close = el("button", { type: "button", text: "Close" });
  const d = modal({ ...o, body: [el("div", { className: "dialog-scroll" }, ...o.body)], buttons: [close], first: close, className: "dialog wide" });
  close.addEventListener("click", () => d.dialog.close());
  return d;
}

// The settings screen: the debug log switch, the log folder button and Start
// over behind an in-page confirm. Text from Go goes in via textContent only.
import { el } from "./dom.ts";
import { toast, toastError } from "./toast.ts";
import { startOverQuestion, startedOver } from "./settings-state.ts";
import type { GoApp } from "./api.d.ts";

let App: GoApp, root: HTMLElement, debug: HTMLInputElement, confirmBox: HTMLElement, startBtn: HTMLButtonElement;
let busy = false;

/** mount builds the sheet. */
export function mount(section: HTMLElement, app: GoApp) {
  App = app;
  root = section;
  debug = el("input", { type: "checkbox" });
  debug.addEventListener("change", async () => {
    try {
      await App.SetDebugLog(debug.checked);
    } catch (err) {
      debug.checked = !debug.checked;
      toastError(err);
    }
  });
  const logs = el("button", { type: "button", text: "Open log folder" });
  logs.addEventListener("click", () => App.OpenLogs().catch(toastError));
  startBtn = el("button", { type: "button", className: "primary", text: "Start over" });
  startBtn.addEventListener("click", askStartOver);
  confirmBox = el("div", { className: "confirm-box", hidden: true });
  confirmBox.setAttribute("role", "group");
  confirmBox.setAttribute("aria-label", "Start over");
  confirmBox.addEventListener("keydown", (e) => { if (e.key === "Escape") closeConfirm(); });
  root.append(
    el("h1", { text: "Settings" }),
    el("section", {}, el("h2", { text: "Debug log" }),
      el("label", {}, debug, " Write a debug log"), el("p", { className: "hint" }, logs)),
    el("section", {}, el("h2", { text: "Start over" }),
      el("p", { className: "hint", text: "Empties finex after saving a backup copy." }), startBtn, confirmBox));
}

/** show closes any open confirm and reads the saved debug switch. */
export async function show() {
  closeConfirm();
  try {
    debug.checked = (await App.Boot()).DebugLog;
  } catch (err) {
    toastError(err);
  }
}

function closeConfirm() {
  confirmBox.hidden = true;
  confirmBox.replaceChildren();
  startBtn.hidden = false;
}

// askStartOver opens the confirm in place of the button; Cancel has focus first.
async function askStartOver() {
  let dir: string;
  try {
    dir = await App.BackupDir();
  } catch (err) {
    toastError(err);
    return;
  }
  const cancel = el("button", { type: "button", text: "Cancel", onclick: closeConfirm });
  const go = el("button", { type: "button", className: "primary", text: "Start over" });
  go.addEventListener("click", async () => {
    if (busy) return;
    busy = true;
    try {
      toast(startedOver(await App.StartOver()));
      closeConfirm();
      document.querySelector<HTMLButtonElement>('[data-screen="setup"]')?.click();
    } catch (err) {
      toastError(err);
    } finally {
      busy = false;
    }
  });
  confirmBox.replaceChildren(el("p", { text: startOverQuestion(dir) }), el("div", { className: "buttons" }, go, cancel));
  confirmBox.hidden = false;
  startBtn.hidden = true;
  cancel.focus();
}

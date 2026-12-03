// The settings screen: the debug log switch, the log folder button and Start
// over behind an in-page confirm. Text from Go goes in via textContent only.
import { confirmBox } from "./confirm.ts";
import type { Confirm } from "./confirm.ts";
import { el } from "./dom.ts";
import { toast, toastError } from "./toast.ts";
import { startOverQuestion, startedOver } from "./settings-state.ts";
import type { GoApp } from "./api.d.ts";

let App: GoApp, debug: HTMLInputElement, debugState: HTMLElement, confirmHost: HTMLElement, startBtn: HTMLButtonElement;
let current: Confirm | undefined;
let busy = false;

/** mount builds the sheet. */
export function mount(section: HTMLElement, app: GoApp) {
  App = app;
  debug = el("input", { type: "checkbox", role: "switch" });
  debugState = el("span", { className: "switch-state", "aria-hidden": "true" });
  debug.addEventListener("change", async () => {
    showState();
    try {
      await App.SetDebugLog(debug.checked);
    } catch (err) {
      debug.checked = !debug.checked;
      showState();
      toastError(err);
    }
  });
  const logs = el("button", { type: "button", text: "Open log folder" });
  logs.addEventListener("click", () => App.OpenLogs().catch(toastError));
  startBtn = el("button", { type: "button", className: "primary", text: "Start over" });
  startBtn.addEventListener("click", askStartOver);
  confirmHost = el("div");
  showState();
  section.append(
    el("h1", { text: "Settings" }),
    el("section", {}, el("h2", { text: "Debug log" }),
      el("label", {}, debug, " Write a debug log", debugState), el("p", { className: "hint" }, logs)),
    el("section", {}, el("h2", { text: "Start over" }),
      el("p", { className: "hint", text: "Empties finex after saving a backup copy." }), startBtn, confirmHost));
}

/** show closes any open confirm and reads the saved debug switch. */
export async function show() {
  closeConfirm();
  try {
    debug.checked = (await App.Boot()).DebugLog;
    showState();
  } catch (err) {
    toastError(err);
  }
}

// showState writes the switch's state as text, so colour never carries it alone.
function showState() {
  debugState.textContent = debug.checked ? "On" : "Off";
}

// closeConfirm drops the open confirm and shows Start over again, leaving focus where it is.
function closeConfirm() {
  current?.close(false);
  current = undefined;
  confirmHost.replaceChildren();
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
  closeConfirm();
  current = confirmBox({
    label: "Start over", opener: startBtn, hideOpener: true, action: "Start over",
    body: [el("p", { text: startOverQuestion(dir) })],
    onConfirm: startOver,
  });
  confirmHost.replaceChildren(current.box);
  current.open();
}

async function startOver() {
  if (busy) return;
  busy = true;
  try {
    const res = await App.StartOver();
    toast(startedOver(res.Backup));
    if (res.Warning) toast(res.Warning, { error: true }); // the reset stands; a step after it failed
    closeConfirm();
    document.querySelector<HTMLButtonElement>('[data-screen="setup"]')?.click();
  } catch (err) {
    toastError(err);
  } finally {
    busy = false;
  }
}

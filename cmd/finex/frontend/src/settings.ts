// The settings screen: the category list and label table (categories.ts), the
// hide-committed and debug log switches, the data and log folder buttons and Start over
// behind an in-page confirm. Text from Go goes in via textContent only.
import * as lists from "./categories.ts";
import { confirmBox } from "./confirm.ts";
import type { Confirm } from "./confirm.ts";
import { el } from "./dom.ts";
import { toast, toastError } from "./toast.ts";
import { startOverQuestion, startedOver } from "./settings-state.ts";
import type { GoApp } from "./api.d.ts";

type Switch = { input: HTMLInputElement; label: HTMLLabelElement; show: () => void };
let App: GoApp, debug: Switch, hide: Switch, confirmHost: HTMLElement, startBtn: HTMLButtonElement, dataPath: HTMLElement;
let current: Confirm | undefined;
let busy = false;

/** mount builds the sheet. */
export function mount(section: HTMLElement, app: GoApp) {
  App = app;
  debug = toggle(" Write a debug log", (on) => App.SetDebugLog(on));
  hide = toggle(" Remove files from the list once committed", (on) => App.SetHideCommitted(on));
  dataPath = el("p", { className: "hint" });
  const data = el("button", { type: "button", text: "Open data folder" });
  data.addEventListener("click", () => App.OpenDataFolder().catch(toastError));
  const logs = el("button", { type: "button", text: "Open log folder" });
  logs.addEventListener("click", () => App.OpenLogs().catch(toastError));
  startBtn = el("button", { type: "button", className: "primary", text: "Start over" });
  startBtn.addEventListener("click", askStartOver);
  confirmHost = el("div");
  const categoriesSection = el("section", { className: "categories" });
  const labelsSection = el("section", { className: "labels" });
  lists.mount(categoriesSection, labelsSection, app);
  section.append(
    el("h1", { text: "Settings" }),
    categoriesSection,
    labelsSection,
    el("section", {}, el("h2", { text: "Files" }), hide.label),
    el("section", {}, el("h2", { text: "Data folder" }), dataPath, el("p", { className: "hint" }, data)),
    el("section", {}, el("h2", { text: "Debug log" }),
      debug.label, el("p", { className: "hint" }, logs)),
    el("section", {}, el("h2", { text: "Start over" }),
      el("p", { className: "hint", text: "Empties finex after saving a backup copy." }), startBtn, confirmHost));
}

/** show closes any open confirm, reloads the lists and reads the saved switches. */
export async function show() {
  closeConfirm();
  void lists.show();
  try {
    const boot = await App.Boot();
    debug.input.checked = boot.DebugLog;
    hide.input.checked = boot.HideCommitted;
    debug.show();
    hide.show();
    dataPath.textContent = await App.DataFolder();
  } catch (err) {
    toastError(err);
  }
}

// toggle is a labelled switch that saves through save and flips back if that
// fails. Its state is written as text, so colour never carries it alone.
function toggle(text: string, save: (on: boolean) => Promise<void>): Switch {
  const input = el("input", { type: "checkbox", role: "switch" });
  const state = el("span", { className: "switch-state", "aria-hidden": "true" });
  const show = () => (state.textContent = input.checked ? "On" : "Off");
  input.addEventListener("change", async () => {
    show();
    try {
      await save(input.checked);
    } catch (err) {
      input.checked = !input.checked;
      show();
      toastError(err);
    }
  });
  show();
  return { input, label: el("label", {}, input, text, state), show };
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
    document.querySelector<HTMLButtonElement>('[data-screen="wallets"]')?.click();
  } catch (err) {
    toastError(err);
  } finally {
    busy = false;
  }
}

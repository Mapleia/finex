// The settings screen: the category list and label table (categories.ts), the
// hide-committed and debug log switches, the data and log folder buttons and Start over
// behind an in-page confirm. Text from Go goes in via textContent only.
import * as lists from "./categories.ts";
import { confirmBox } from "./confirm.ts";
import type { Confirm } from "./confirm.ts";
import { el } from "./dom.ts";
import { resetTips, tip } from "./tips.ts";
import { toast, toastError } from "./toast.ts";
import { startOverQuestion, startedOver, resetExportsText, exportsReset } from "./settings-state.ts";
import type { GoApp } from "./api.d.ts";

type Switch = { input: HTMLInputElement; label: HTMLLabelElement; show: () => void };
let App: GoApp, debug: Switch, hide: Switch, confirmHost: HTMLElement, startBtn: HTMLButtonElement, dataPath: HTMLElement;
let formatSelect: HTMLSelectElement, resetBtn: HTMLButtonElement, resetHost: HTMLElement, tipsBtn: HTMLButtonElement;
let current: Confirm | undefined, resetConfirm: Confirm | undefined;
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
  formatSelect = el("select", { id: "export-format" });
  formatSelect.addEventListener("change", saveFormat);
  tipsBtn = el("button", { type: "button", text: "Show tips again" });
  tipsBtn.addEventListener("click", () => resetTips().catch(toastError));
  resetBtn = el("button", { type: "button", text: "Reset export history" });
  resetBtn.addEventListener("click", askReset);
  resetHost = el("div");
  const categoriesSection = el("section", { className: "categories" });
  const labelsSection = el("section", { className: "labels" });
  lists.mount(categoriesSection, labelsSection, app);
  section.append(
    el("h1", { text: "Settings" }),
    categoriesSection,
    labelsSection,
    el("section", {},
      el("h2", { text: "Budgeting app" }),
      el("label", { className: "check" }, "Export files for", formatSelect),
      tip("settings-reset-exports", "Export history", "Forget that rows were exported, for example when you move to another app."),
      resetBtn, resetHost),
    el("section", {}, el("h2", { text: "Files" }), hide.label),
    el("section", {}, el("h2", { text: "Tips" }), tipsBtn),
    el("section", {}, el("h2", { text: "Data folder" }), dataPath, el("p", { className: "hint" }, data)),
    el("section", {}, el("h2", { text: "Debug log" }),
      debug.label, el("p", { className: "hint" }, logs)),
    el("section", {}, el("h2", { text: "Start over" }),
      tip("settings-start-over", "Backup copy", "Empties finex after saving a backup copy."), startBtn, confirmHost));
}

/** show closes any open confirm, reloads the lists and reads the saved switches. */
export async function show() {
  closeConfirm();
  void lists.show();
  void loadFormats().catch(toastError);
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
  return { input, label: el("label", { className: "check" }, input, text, state), show };
}

// closeConfirm drops the open confirms and shows their buttons again, leaving focus where it is.
function closeConfirm() {
  current?.close(false);
  current = undefined;
  confirmHost.replaceChildren();
  resetConfirm?.close(false);
  resetConfirm = undefined;
  resetHost.replaceChildren();
}

// loadFormats fills the budgeting app select from Go and picks the saved format.
async function loadFormats() {
  const s = await App.ExportSettings();
  const options = s.Formats.map((f) => el("option", { value: f.ID, text: f.Name }));
  // A stored ID no format has gets its own disabled option, so the select shows it and any real choice repairs it.
  if (!s.Formats.some((f) => f.ID === s.Format)) {
    options.unshift(el("option", { value: s.Format, text: `Unknown format: ${s.Format}`, disabled: true }));
  }
  formatSelect.replaceChildren(...options);
  formatSelect.value = s.Format;
}

// saveFormat saves the picked format; a failure puts the saved one back and shows Go's text.
async function saveFormat() {
  try {
    await App.SetExportFormat(formatSelect.value);
  } catch (err) {
    toastError(err);
    await loadFormats().catch(toastError);
  }
}

// askReset opens the reset confirm in place of the button; Cancel has focus first.
async function askReset() {
  let dir: string;
  try {
    dir = await App.BackupDir();
  } catch (err) {
    toastError(err);
    return;
  }
  closeConfirm();
  const t = resetExportsText(dir);
  resetConfirm = confirmBox({
    label: "Reset export history", opener: resetBtn, hideOpener: true, action: "Reset export history",
    body: [el("p", { text: t.question }), el("ul", {}, ...t.effects.map((e) => el("li", { text: e })))],
    onConfirm: resetExports,
  });
  resetHost.replaceChildren(resetConfirm.box);
  resetConfirm.open();
}

async function resetExports() {
  if (busy) return;
  busy = true;
  try {
    toast(exportsReset(await App.ResetExports()));
    closeConfirm();
    void lists.show(); // the label table counts exported rows; other screens reload when opened
  } catch (err) {
    toastError(err);
  } finally {
    busy = false;
  }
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

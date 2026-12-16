// The settings screen, in vertical tabs (side-tabs.ts): the category list and label
// table (categories.ts), the export format and its history reset, the app switches
// and folder buttons, and Start over. Start over and the reset ask in a modal dialog.
// Text from Go goes in via textContent only.
import * as lists from "./categories.ts";
import { confirmDialog } from "./confirm.ts";
import type { ConfirmDialog } from "./confirm.ts";
import { el } from "./dom.ts";
import { sideTabs } from "./side-tabs.ts";
import { applyTheme, savedTheme, THEMES } from "./theme.ts";
import type { Theme } from "./theme.ts";
import { resetTips, tip } from "./tips.ts";
import { toast, toastError } from "./toast.ts";
import { missingText } from "./files-state.ts";
import { startOverQuestion, startedOver, resetExportsText, exportsReset } from "./settings-state.ts";
import type { GoApp, On } from "./api.d.ts";
import type { FolderView } from "./models.d.ts";

type Switch = { input: HTMLInputElement; label: HTMLLabelElement; show: () => void };
let App: GoApp, debug: Switch, hide: Switch, commit: Switch, folderPath: HTMLElement, folderMissing: HTMLElement, stopBtn: HTMLButtonElement, dialogHost: HTMLElement, startBtn: HTMLButtonElement, dataPath: HTMLElement;
let formatSelect: HTMLSelectElement, resetBtn: HTMLButtonElement, tipsBtn: HTMLButtonElement;
let current: ConfirmDialog | undefined;
let busy = false;

/** mount builds the sheet. */
export function mount(section: HTMLElement, app: GoApp, on: On) {
  App = app;
  debug = toggle(" Write a debug log", (on) => App.SetDebugLog(on));
  hide = toggle(" Remove files from the list once committed", (on) => App.SetHideCommitted(on));
  commit = toggle(" Commit statements that pass every check", (on) => App.SetFolderCommit(on));
  folderPath = el("p", { className: "hint" });
  folderMissing = el("p", { className: "hint error" });
  const choose = el("button", { type: "button", text: "Choose folder" });
  choose.addEventListener("click", () => App.ChooseStatementFolder().then(paintFolder).catch(toastError));
  stopBtn = el("button", { type: "button", text: "Stop using this folder" });
  stopBtn.addEventListener("click", () => App.StopStatementFolder().then((f) => {
    paintFolder(f);
    if (stopBtn.hidden) choose.focus(); // Stop hides itself; focus goes to what is left
  }).catch(toastError));
  commit.label.className = "check spaced";
  on("folder:looked", (look) => paintFolder(look.Folder));
  dataPath = el("p", { className: "hint" });
  const data = el("button", { type: "button", text: "Open data folder" });
  data.addEventListener("click", () => App.OpenDataFolder().catch(toastError));
  const logs = el("button", { type: "button", text: "Open log folder" });
  logs.addEventListener("click", () => App.OpenLogs().catch(toastError));
  startBtn = el("button", { type: "button", className: "danger", text: "Start over" });
  startBtn.addEventListener("click", askStartOver);
  dialogHost = el("div");
  formatSelect = el("select", { id: "export-format" });
  formatSelect.addEventListener("change", saveFormat);
  tipsBtn = el("button", { type: "button", text: "Show tips again" });
  tipsBtn.addEventListener("click", () => resetTips().catch(toastError));
  const theme = el("select", {}, ...Object.entries(THEMES).map(([value, text]) => el("option", { value, text })));
  theme.value = savedTheme();
  theme.addEventListener("change", () => applyTheme(theme.value as Theme));
  resetBtn = el("button", { type: "button", text: "Reset export history" });
  resetBtn.addEventListener("click", askReset);
  const categoriesSection = el("section", { className: "categories" });
  const labelsSection = el("section", { className: "labels" });
  lists.mount(categoriesSection, labelsSection, app);
  const panel = (...groups: HTMLElement[]) => el("div", {}, ...groups);
  const tabs = sideTabs("settings", "Settings", [
    { id: "categories", label: "Categories", panel: panel(categoriesSection) },
    { id: "labels", label: "Labels", panel: panel(labelsSection) },
    { id: "export", label: "Export", panel: panel(
      el("section", {}, el("h2", { text: "Budgeting app" }),
        el("label", { className: "check" }, "Export files for", formatSelect)),
      exportHistory(resetBtn)) },
    { id: "app", label: "App", panel: panel(
      el("section", {}, el("h2", { text: "Appearance" }), el("label", { className: "check" }, "Theme", theme)),
      el("section", {}, el("h2", { text: "Files" }), hide.label),
      el("section", {}, el("h2", { text: "Statement folder" }), folderPath, folderMissing,
        el("div", { className: "buttons" }, choose, stopBtn), commit.label),
      el("section", {}, el("h2", { text: "Tips" }), tipsBtn),
      el("section", {}, el("h2", { text: "Data folder" }), dataPath, el("p", { className: "hint" }, data)),
      el("section", {}, el("h2", { text: "Debug log" }), debug.label, el("p", { className: "hint" }, logs))) },
    { id: "start-over", label: "Start over", panel: panel(startOverSection()) },
  ]);
  section.append(el("h1", { text: "Settings" }), tabs.root, dialogHost);
}

/** show closes any open confirm, reloads the lists and reads the saved switches. */
export async function show() {
  closeConfirm();
  void lists.show();
  void loadFormats().catch(toastError);
  void App.StatementFolder().then(paintFolder).catch(toastError);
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

// paintFolder shows the statement folder: its path, or the line saying it can't be found;
// Stop and the switch only once a folder is chosen.
function paintFolder(f: FolderView) {
  folderPath.textContent = f.Path;
  folderPath.hidden = !f.Path || f.Missing;
  folderMissing.textContent = missingText(f);
  folderMissing.hidden = !folderMissing.textContent;
  stopBtn.hidden = commit.label.hidden = !f.Path;
  commit.input.checked = f.Commit;
  commit.show();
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

// closeConfirm closes the open dialog and drops it; refocus gives focus back to its button.
function closeConfirm(refocus = false) {
  current?.close(refocus);
  current = undefined;
  dialogHost.replaceChildren();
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

// askReset asks in a dialog; Cancel has focus first.
async function askReset() {
  let dir: string;
  try {
    dir = await App.BackupDir();
  } catch (err) {
    toastError(err);
    return;
  }
  const t = resetExportsText(dir);
  ask({
    label: "Reset export history", opener: resetBtn, action: "Reset export history",
    body: [el("p", { text: t.question }), el("ul", {}, ...t.effects.map((e) => el("li", { text: e })))],
    onConfirm: resetExports,
  });
}

// ask replaces any open dialog with a new one and opens it.
function ask(o: Parameters<typeof confirmDialog>[0]) {
  closeConfirm();
  current = confirmDialog(o);
  dialogHost.replaceChildren(current.dialog);
  current.open();
}

async function resetExports() {
  if (busy) return;
  busy = true;
  try {
    toast(exportsReset(await App.ResetExports()));
    closeConfirm(true);
    void lists.show(); // the label table counts exported rows; other screens reload when opened
  } catch (err) {
    toastError(err);
  } finally {
    busy = false;
  }
}

// askStartOver asks in a dialog; Cancel has focus first.
async function askStartOver() {
  let dir: string;
  try {
    dir = await App.BackupDir();
  } catch (err) {
    toastError(err);
    return;
  }
  ask({ label: "Start over", opener: startBtn, action: "Start over", body: [el("p", { text: startOverQuestion(dir) })], onConfirm: startOver });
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

// exportHistory is the Export history section: its tip's (?) sits in the heading once dismissed.
function exportHistory(resetBtn: HTMLElement) {
  const h2 = el("h2", { text: "Export history" });
  return el("section", {}, h2, el("div", { className: "buttons" }, resetBtn,
    tip("settings-reset-exports", "Export history", "Forget that rows were exported, for example when you move to another app.", h2)));
}

// startOverSection is the Start over section, its tip's (?) in the heading like Export history's.
function startOverSection() {
  const h2 = el("h2", { text: "Start over" });
  return el("section", {}, h2, el("div", { className: "buttons" }, startBtn,
    tip("settings-start-over", "Start over", "Empties finex after saving a backup copy.", h2)));
}

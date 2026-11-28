// Wires the page to the Go side (window.go.main.App, internal/appcore).
// Each screen module exports mount(section, app, on) and show().
// Text from Go only ever goes in via textContent, never innerHTML.
import { errorText } from "./toast.ts";
import * as setup from "./setup.ts";
import * as files from "./files.ts";
import * as wallets from "./wallets.ts";
import * as categorize from "./categorize.ts";

const screens = { setup, files, categorize, wallets };
const PDF_FIX = "PDF statements can't be read: pdftotext wasn't found. Put pdftotext.exe in the bin folder next to finex.exe, or set FINEX_PDFTOTEXT to its path, then restart finex.";
const $ = (id) => document.getElementById(id);

// Wails injects window.go after the page's scripts may already be running.
function ready() {
  return new Promise((resolve) => {
    const check = () => (window.go?.main?.App && window.runtime ? resolve() : setTimeout(check, 10));
    check();
  });
}

function banner(text) {
  const p = document.createElement("p");
  p.className = "banner";
  p.textContent = text;
  $("banners").append(p);
}

function pick(name) {
  for (const [n, mod] of Object.entries(screens)) {
    $(n).hidden = n !== name;
    document.querySelector(`[data-screen="${n}"]`).setAttribute("aria-current", n === name ? "page" : "false");
    if (n === name) mod.show();
  }
}

await ready();
const App = window.go.main.App;
const state = await App.Boot();

if (state.Error) banner(state.Error);
if (!state.PDFReader) banner(PDF_FIX);

const debug = $("debug-log");
debug.checked = state.DebugLog;
debug.addEventListener("change", async () => {
  try {
    await App.SetDebugLog(debug.checked);
  } catch (err) {
    debug.checked = !debug.checked;
    banner(errorText(err));
  }
});
$("open-logs").addEventListener("click", () => App.OpenLogs());

if (state.Error) {
  for (const b of document.querySelectorAll("[data-screen]")) b.disabled = true;
  debug.disabled = true;
} else {
  for (const [n, mod] of Object.entries(screens)) mod.mount($(n), App, window.runtime.EventsOn);
  // Installs Wails' window drop listeners; without this no drop reaches Go's OnFileDrop.
  // The paths go to Go's handler, so the page callback is empty.
  window.runtime.OnFileDrop(() => {}, true);
  for (const b of document.querySelectorAll("[data-screen]")) b.addEventListener("click", () => pick(b.dataset.screen));
  pick("setup");
}

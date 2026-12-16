// Wires the page to the Go side (window.go.main.App, internal/appcore).
// Each screen module exports mount(section, app, on) and show().
// Text from Go only ever goes in via textContent, never innerHTML.
import type { GoApp, On, Runtime } from "./api.d.ts";
import type { FileView } from "./models.d.ts";
import { el } from "./dom.ts";
import { toastError } from "./toast.ts";
import { initTips } from "./tips.ts";
import { applyTheme, savedTheme } from "./theme.ts";
import * as files from "./files.ts";
import * as wallets from "./wallets.ts";
import * as categorize from "./categorize.ts";
import * as transfers from "./transfers.ts";
import * as settings from "./settings.ts";

/** What every screen module exports. */
interface Screen {
  mount(section: HTMLElement, app: GoApp, on: On, newWallet: (view: FileView, index: number) => void): void;
  show(): void | Promise<void>;
}

const screens: Record<string, Screen> = { files, transfers, categorize, wallets, settings };
const PDF_FIX = "PDF statements can't be read: pdftotext wasn't found. Put pdftotext.exe in the bin folder next to finex.exe, or set FINEX_PDFTOTEXT to its path, then restart finex.";

// $ returns an element index.html declares.
function $<T extends HTMLElement = HTMLElement>(id: string): T {
  const e = document.getElementById(id);
  if (!e) throw new Error(`index.html has no #${id}`);
  return e as T;
}

// Wails injects window.go after the page's scripts may already be running.
function ready(): Promise<{ App: GoApp; runtime: Runtime }> {
  return new Promise((resolve) => {
    const check = () => {
      const App = window.go?.main?.App;
      const runtime = window.runtime;
      if (App && runtime) resolve({ App, runtime });
      else setTimeout(check, 10);
    };
    check();
  });
}

function banner(text: string) {
  $("banners").append(el("p", { className: "banner", text }));
}

function pick(name: string) {
  for (const [n, mod] of Object.entries(screens)) {
    $(n).hidden = n !== name;
    document.querySelector(`[data-screen="${n}"]`)!.setAttribute("aria-current", n === name ? "page" : "false");
    if (n === name) mod.show();
  }
}

// newWallet opens the Wallets screen's account form, filled in from statement
// index of the pending file view. Go builds the draft; the page sends only the ID and index.
async function newWallet(view: FileView, index: number) {
  try {
    wallets.editDraft(await App.AccountDraft(view.ID, index));
    pick("wallets");
  } catch (err) {
    toastError(err);
  }
}

const { App, runtime } = await ready();
applyTheme(savedTheme()); // the title bar starts out following Windows
const state = await App.Boot();

if (state.Error) banner(state.Error);
if (!state.PDFReader) banner(PDF_FIX);

const tabs = document.querySelectorAll<HTMLButtonElement>("[data-screen]");
if (state.Error) {
  for (const b of tabs) b.disabled = true;
} else {
  await initTips(App); // before the screens, which build their tips in mount
  for (const [n, mod] of Object.entries(screens)) mod.mount($(n), App, runtime.EventsOn, newWallet);
  // Installs Wails' window drop listeners; without this no drop reaches Go's OnFileDrop.
  // The paths go to Go's handler, so the page callback is empty.
  runtime.OnFileDrop(() => {}, true);
  for (const b of tabs) b.addEventListener("click", () => pick(b.dataset.screen ?? ""));
  pick("wallets");
}

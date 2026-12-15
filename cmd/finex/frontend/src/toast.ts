// Toasts: short messages in the bottom-right corner, stacked like cards with the
// newest in front. Each closes on its ×, and by itself after a few seconds in
// front unless it stays.
// Text goes in via textContent only.

import { el } from "./dom.ts";

const SHOW_MS = 6000;

// errorText is the error's own message, never a stack trace or "Error:" prefix.
// err is whatever a promise rejected with: Wails rejects with an Error.
export function errorText(err: unknown): string {
  const text = typeof err === "string" ? err : (err as { message?: string } | null | undefined)?.message ?? String(err);
  return text.split("\n")[0];
}

// toastError shows an error toast with err's own message.
export function toastError(err: unknown) {
  toast(errorText(err), { error: true });
}

// whileDisabled runs run with button disabled, so a click can't start it twice; a rejection is an error toast.
export async function whileDisabled(button: HTMLButtonElement, run: () => Promise<unknown>) {
  button.disabled = true;
  try {
    await run();
  } catch (err) {
    toastError(err);
  } finally {
    button.disabled = false;
  }
}

let region: HTMLDivElement | undefined;
let clock: ReturnType<typeof setTimeout> | undefined; // the front toast's time
const staying = new WeakSet<Element>();

// toast shows text in front of the others and returns a function that closes it.
// error toasts are announced at once (role="alert"). One with stay set is for work
// the user didn't start and may not be watching: only × or the caller closes it.
// busy adds a spinner.
export function toast(text: string, { error = false, stay = false, busy = false }: { error?: boolean; stay?: boolean; busy?: boolean } = {}): () => void {
  if (!region) document.body.append(region = el("div", { className: "toasts", "aria-live": "polite" }));
  const close = () => {
    box.remove();
    time();
  };
  const box = el("div", { className: error ? "toast error-toast" : "toast", role: error ? "alert" : "status" },
    ...(busy ? [el("span", { className: "spinner", "aria-hidden": "true" })] : []),
    el("p", { text }),
    el("button", { type: "button", text: "×", "aria-label": "Dismiss", onclick: close }));
  if (stay) staying.add(box);
  region!.append(box);
  time();
  return close;
}

// time gives the front toast its few seconds, unless it stays. Those behind it
// wait, so none goes before it was seen.
function time() {
  clearTimeout(clock);
  const front = region?.lastElementChild;
  if (!front || staying.has(front)) return;
  clock = setTimeout(() => {
    front.remove();
    time();
  }, SHOW_MS);
}

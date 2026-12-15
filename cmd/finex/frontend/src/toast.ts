// Toasts: short messages in the bottom-right corner, for problems the user can
// fix in a field. Each closes itself after a few seconds or on its ×.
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

// toast shows text; error toasts are announced at once (role="alert").
export function toast(text: string, { error = false }: { error?: boolean } = {}) {
  const r = (region ??= document.body.appendChild(el("div", { className: "toasts", "aria-live": "polite" })));
  const remove = () => slide(r, () => box.remove());
  const box = el("div", { className: error ? "toast error-toast" : "toast", role: error ? "alert" : "status" },
    el("p", { text }),
    el("button", { type: "button", text: "×", "aria-label": "Dismiss", onclick: remove }));
  slide(r, () => r.append(box));
  setTimeout(remove, SHOW_MS);
}

// slide runs change, then moves the toasts that shifted from their old place to
// their new one, so a new toast visibly pushes the older ones up. It skips the
// motion when the user asks for reduced motion.
function slide(region: HTMLElement, change: () => void) {
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return change();
  const kept = [...region.children] as HTMLElement[];
  const before = kept.map((t) => t.getBoundingClientRect().top); // where each is drawn now, mid-slide too
  change();
  kept.forEach((t) => t.getAnimations().forEach((a) => a.cancel())); // so after is layout alone
  kept.forEach((t, i) => {
    const dy = before[i] - t.getBoundingClientRect().top;
    if (t.isConnected && dy) t.animate([{ transform: `translateY(${dy}px)` }, { transform: "none" }], { duration: 180, easing: "ease-out" });
  });
}

// Toasts: short messages in the bottom-right corner, for problems the user can
// fix in a field. Each closes itself after a few seconds or on its ×.
// Text goes in via textContent only.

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


// toastWarning shows res.Warning, the note that an irreversible change (Start
// over) stands but a step after it failed, as an error toast. It does nothing
// when Warning is "".
export function toastWarning(res: { Warning: string }) {
  if (res.Warning) toast(res.Warning, { error: true });
}

let region: HTMLDivElement | undefined;

// toast shows text; error toasts are announced at once (role="alert").
export function toast(text: string, { error = false }: { error?: boolean } = {}) {
  if (!region) {
    region = document.createElement("div");
    region.className = "toasts";
    region.setAttribute("aria-live", "polite");
    document.body.append(region);
  }
  const box = document.createElement("div");
  box.className = error ? "toast error-toast" : "toast";
  box.setAttribute("role", error ? "alert" : "status");
  const msg = document.createElement("p");
  msg.textContent = text;
  const close = document.createElement("button");
  close.type = "button";
  close.textContent = "×";
  close.setAttribute("aria-label", "Dismiss");
  const remove = () => slide(() => box.remove());
  close.addEventListener("click", remove);
  box.append(msg, close);
  const r = region; // narrowed, for the closure
  slide(() => r.append(box));
  setTimeout(remove, SHOW_MS);
}

// slide runs change, then moves the toasts that shifted from their old place to
// their new one, so a new toast visibly pushes the older ones up. It skips the
// motion when the user asks for reduced motion, or where there is no layout (tests).
function slide(change: () => void) {
  const still = typeof matchMedia !== "function" || matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (still || !region) return change();
  const kept = [...region.children] as HTMLElement[];
  const before = kept.map((t) => t.getBoundingClientRect().top); // where each is drawn now, mid-slide too
  change();
  kept.forEach((t) => t.getAnimations().forEach((a) => a.cancel())); // so after is layout alone
  kept.forEach((t, i) => {
    const dy = before[i] - t.getBoundingClientRect().top;
    if (t.isConnected && dy) t.animate([{ transform: `translateY(${dy}px)` }, { transform: "none" }], { duration: 180, easing: "ease-out" });
  });
}

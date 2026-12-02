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
  const remove = () => box.remove();
  close.addEventListener("click", remove);
  box.append(msg, close);
  region.append(box);
  setTimeout(remove, SHOW_MS);
}

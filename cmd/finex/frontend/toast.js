// Toasts: short messages in the bottom-right corner, for problems the user can
// fix in a field. Each closes itself after a few seconds or on its ×.
// Text goes in via textContent only.

const SHOW_MS = 6000;

// errorText is the error's own message, never a stack trace or "Error:" prefix.
export function errorText(err) {
  const text = typeof err === "string" ? err : err?.message ?? String(err);
  return text.split("\n")[0];
}

let region;

// toast shows text; error toasts are announced at once (role="alert").
export function toast(text, { error = false } = {}) {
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

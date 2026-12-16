// The light or dark theme. The choice is the page's own, so it stays in
// localStorage (the webview folder); the script in index.html's head puts it on
// the page before the first paint.

/** THEMES lists the choices by the value saved for each. */
export const THEMES = { system: "Same as Windows", light: "Light", dark: "Dark" };
export type Theme = keyof typeof THEMES;

/** savedTheme is the saved choice, or "system" without a valid one. */
export function savedTheme(): Theme {
  const t = localStorage.getItem("theme") ?? "";
  return Object.hasOwn(THEMES, t) ? t as Theme : "system";
}

/** applyTheme puts t on the page and the window's title bar, and saves it. */
export function applyTheme(t: Theme) {
  document.documentElement.dataset.theme = t;
  localStorage.setItem("theme", t);
  const bar = window.runtime!;
  if (t === "dark") bar.WindowSetDarkTheme();
  else if (t === "light") bar.WindowSetLightTheme();
  else bar.WindowSetSystemDefaultTheme();
}

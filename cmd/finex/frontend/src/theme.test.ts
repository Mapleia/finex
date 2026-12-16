import test from "node:test";
import assert from "node:assert/strict";
import { applyTheme, savedTheme } from "./theme.ts";

function fakes(stored?: string) {
  const store = new Map(stored === undefined ? [] : [["theme", stored]]);
  const root = { dataset: {} as Record<string, string> };
  const bar: string[] = [];
  Object.assign(globalThis, {
    document: { documentElement: root },
    localStorage: { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v) },
    window: { runtime: { WindowSetDarkTheme: () => bar.push("dark"), WindowSetLightTheme: () => bar.push("light"), WindowSetSystemDefaultTheme: () => bar.push("system") } },
  });
  return { root, bar };
}

test("a theme reaches the page and the title bar, and is there at the next start", () => {
  const { root, bar } = fakes();
  for (const t of ["dark", "light", "system"] as const) {
    applyTheme(t);
    assert.equal(root.dataset.theme, t);
    assert.equal(savedTheme(), t);
  }
  assert.deepEqual(bar, ["dark", "light", "system"]);
});

test("with nothing or an unknown theme saved, finex follows Windows", () => {
  for (const stored of [undefined, "", "sepia"]) {
    fakes(stored);
    assert.equal(savedTheme(), "system", String(stored));
  }
});

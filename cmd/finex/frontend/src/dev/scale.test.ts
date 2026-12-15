import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";

const dir = new URL("../../", import.meta.url);

// Spacing and type size come from the scale variables in :root, never a raw px value.
const DECL = /(?:^|[{;\s])(margin(?:-[a-z]+)?|padding(?:-[a-z]+)?|gap|row-gap|column-gap|font-size|font)\s*:\s*([^;}]*)/g;
const RAW_PX = /\d(?:\.\d+)?px/;

/** Lines holding a raw px value in a spacing or font declaration outside :root, as "line: text". */
function rawPx(css: string): string[] {
  const lines = css.replace(/\/\*[\s\S]*?\*\//g, (c) => c.replace(/[^\n]/g, "")).split("\n");
  const found: string[] = [];
  let inRoot = false;
  lines.forEach((line, i) => {
    if (line.startsWith(":root")) inRoot = true;
    if (!inRoot) {
      for (const [, prop, value] of line.matchAll(DECL)) {
        if (RAW_PX.test(value)) found.push(`${i + 1}: ${prop}: ${value.trim()}`);
      }
    }
    if (inRoot && line.trim() === "}") inRoot = false;
  });
  return found;
}

test("no CSS file sets spacing or font size in raw px outside :root", () => {
  const bad: string[] = [];
  for (const f of readdirSync(dir).filter((n) => n.endsWith(".css"))) {
    for (const hit of rawPx(readFileSync(new URL(f, dir), "utf8"))) bad.push(`${f}:${hit}`);
  }
  assert.deepEqual(bad, []);
});

test("raw px fails; scale variables, borders, layout sizes and :root pass", () => {
  assert.equal(rawPx("a { margin: 4px 0; }").length, 1);
  assert.equal(rawPx("a { gap: 1px 8px; font: 600 15px var(--head); }").length, 2);
  assert.equal(rawPx("a { padding-block: 2.5px; }").length, 1);
  assert.deepEqual(rawPx(":root {\n  --space-1: 4px;\n  --text-sm: 12px;\n}\na { margin: var(--space-1) 0; font-size: var(--text-sm); }"), []);
  assert.deepEqual(rawPx("a { border: 1px solid red; width: 360px; max-width: 9px; min-height: 30px; }"), []);
  assert.deepEqual(rawPx("/* margin: 4px */ a { margin: 0; }"), []);
});

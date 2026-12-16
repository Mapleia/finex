import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { ratio, tokens, failures } from "./contrast.ts";

const css = readFileSync(new URL("../../styles.css", import.meta.url), "utf8");

// Every text colour on every background it is drawn on. 3 is for non-text:
// control borders and the focus ring.
const PAIRS = [
  ["ink", "ground", 4.5], ["ink", "sheet", 4.5], ["ink", "mark", 4.5], ["muted", "mark", 4.5], ["ink", "hover", 4.5], ["ink", "selection", 4.5], ["muted", "selection", 4.5], ["error", "selection", 4.5], ["warn", "selection", 4.5], ["proof", "selection", 4.5],
  ["muted", "sheet", 4.5], ["muted", "ground", 4.5], ["muted", "hover", 4.5], ["error", "ground", 4.5], ["warn", "ground", 4.5], ["proof", "ground", 4.5], ["error", "hover", 4.5],
  ["proof", "sheet", 4.5], ["error", "sheet", 4.5], ["warn", "sheet", 4.5], ["warn", "ground", 4.5],
  ["on-ink", "ink", 4.5], ["on-ink", "ink-hover", 4.5], ["on-ink", "error", 4.5], ["on-ink", "error-hover", 4.5],
  ["control", "sheet", 3],
];

test("ratio matches known WCAG values", () => {
  assert.equal(ratio("#000000", "#ffffff").toFixed(1), "21.0");
  assert.equal(ratio("#777777", "#ffffff").toFixed(2), "4.48");
});

test("every token pair in styles.css meets its minimum, in light and in dark", () => {
  const light = tokens(css, "light"), dark = tokens(css, "dark");
  assert.deepEqual(failures(light, PAIRS), []);
  assert.deepEqual(failures(dark, PAIRS), []);
  for (const name of Object.keys(light)) assert.notEqual(light[name], dark[name], `${name} has one colour for both themes`);
});

test("a bad pair and a missing token both fail", () => {
  const t = { light: "#777777", white: "#ffffff" };
  assert.equal(failures(t, [["light", "white", 4.5]]).length, 1);
  assert.equal(failures(t, [["nope", "white", 4.5]]).length, 1);
});

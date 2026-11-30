import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";

const frontend = new URL("../", import.meta.url);

test("index.html links every stylesheet in the frontend folder", () => {
  const html = readFileSync(new URL("index.html", frontend), "utf8");
  const sheets = readdirSync(frontend).filter((f) => f.endsWith(".css"));
  assert.ok(sheets.length >= 7, `found only ${sheets.join(", ")}`);
  const unlinked = sheets.filter((f) => !html.includes(`<link rel="stylesheet" href="${f}">`));
  assert.deepEqual(unlinked, [], "stylesheets index.html doesn't link");
});

import test from "node:test";
import assert from "node:assert/strict";
import { count } from "./count.ts";

test("count picks the singular only for exactly one", () => {
  assert.equal(count(1, "row", "rows"), "1 row");
  assert.equal(count(0, "row", "rows"), "0 rows");
  assert.equal(count(2, "category", "categories"), "2 categories");
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { sumLines } from "./sums.js";

const kinds = (lines) => lines.map((l) => `${l.kind}:${l.label}=${l.value}`);

test("a balanced statement ends on its printed closing as the total", () => {
  const s = { Opening: "100.00", In: "50.00", InRows: 1, Out: "-20.00", OutRows: 3, RowsSum: "130.00", Closing: "130.00", OffBy: "" };
  assert.deepEqual(kinds(sumLines(s)), [
    "line:Opening=100.00", "line:In, 1 row=50.00", "line:Out, 3 rows=-20.00", "total:Closing, as printed=130.00",
  ]);
});

test("a red statement shows its working lines and ends on Off by", () => {
  const s = { Opening: "100.00", RowsSum: "130.00", Closing: "135.00", OffBy: "5.00" };
  assert.deepEqual(kinds(sumLines(s)), [
    "line:Opening=100.00", "line:Closing, from rows=130.00", "muted:Closing, as printed=135.00", "off:Off by=5.00",
  ]);
});

test("without a row sum the closing is not proven, so there is no total", () => {
  const lines = sumLines({ Opening: "", RowsSum: "", Closing: "88.00", OffBy: "" });
  assert.deepEqual(kinds(lines), ["line:Closing, as printed=88.00"]);
});

test("a row sum that differs from the closing is never a total, even without OffBy", () => {
  const lines = sumLines({ Opening: "1.00", RowsSum: "2.00", Closing: "3.00" });
  assert.ok(!lines.some((l) => l.kind === "total" || l.kind === "off"));
});

test("empty strings and missing fields add no lines", () => {
  assert.deepEqual(sumLines({}), []);
  assert.deepEqual(sumLines({ RowsSum: "", Closing: "" }), []);
});

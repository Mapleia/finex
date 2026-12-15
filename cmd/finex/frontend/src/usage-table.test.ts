import { test } from "node:test";
import assert from "node:assert/strict";
import { rowsTable, usageTable } from "./usage-table.ts";
import { FakeEl, install } from "./dev/fakedom.ts";

const text = (n: unknown): string => (n instanceof FakeEl ? (n.children.length ? n.children.map(text).join("") : n.textContent) : String(n));
const cells = (tr: FakeEl) => tr.children.map(text);
// rows returns the body rows of a table: [thead, tbody].
const body = (t: unknown) => ((t as FakeEl).children[1] as FakeEl).children as FakeEl[];
const head = (t: unknown) => (((t as FakeEl).children[0] as FakeEl).children[0] as FakeEl).children as FakeEl[];

const items = [{ Name: "Food", Rows: 5, Rules: 2, Exported: 1 }, { Name: "Gifts", Rows: 0, Rules: 0, Exported: 0 }];

test("usageTable has a header row, a row per item with its counts, and a View button naming the kind and item", () => {
  install();
  const viewed: string[] = [];
  const t = usageTable({ kind: "category", items, onView: (u, opener) => viewed.push(`${u.Name}:${opener.tag}`) });
  assert.deepEqual(head(t).map(text), ["Category", "Rows", "Rules", "Exported", "Actions"]);
  assert.deepEqual(body(t).map((r) => cells(r).slice(0, 4)), [["Food", "5", "2", "1"], ["Gifts", "0", "0", "0"]]);
  const view = (t as unknown as FakeEl).find("View rows with category Gifts");
  assert.equal(view.textContent, "View");
  view.dispatch("click");
  assert.deepEqual(viewed, ["Gifts:button"]);
});

test("usageTable heads the first column by kind and labels its View buttons", () => {
  install();
  const t = usageTable({ kind: "label", items, onView() {} });
  assert.equal(text(head(t)[0]), "Label");
  assert.ok((t as unknown as FakeEl).find("View rows with label Food"));
});

test("usageTable puts a name, actions, the rows after an item's row, and the foot rows where the caller says", () => {
  install();
  const mk = (tag: string) => new FakeEl(tag);
  const extra = mk("tr");
  const foot = mk("tr");
  const t = usageTable({
    kind: "category", items, onView() {},
    name: (u) => `[${u.Name}]`,
    actions: (u) => (u.Name === "Food" ? { buttons: [mk("button") as any], rows: [extra as any] } : { buttons: [] }),
    foot: [foot as any],
  });
  const rows = body(t);
  assert.equal(text(rows[0].children[0]), "[Food]");
  assert.equal(rows[0].children[4].children.length, 2); // View, then the caller's button
  assert.equal(rows[1], extra);
  assert.equal(rows[3], foot);
  assert.equal(rows.length, 4);
  assert.equal(rows[2].children[4].children.length, 1); // Gifts: View only
});

test("rowsTable lists date, wallet, description, amount, the other of category and labels, and the export date", () => {
  install();
  const rows = [
    { Date: "2024-01-10", Wallet: "Main", Description: "SAMPLE CAFE", Amount: "-12.34", Category: "Food", Labels: ["Home", "Trip"], Exported: "2024-02-01" },
    { Date: "2024-01-05", Wallet: "Main", Description: "SAMPLE SHOP", Amount: "-1.00", Category: "", Labels: [], Exported: "" },
  ];
  const byCategory = rowsTable("category", rows);
  assert.deepEqual(head(byCategory).map(text), ["Date", "Wallet", "Description", "Amount", "Labels", "Exported"]);
  assert.deepEqual(body(byCategory).map(cells), [
    ["2024-01-10", "Main", "SAMPLE CAFE", "-12.34", "Home, Trip", "2024-02-01"],
    ["2024-01-05", "Main", "SAMPLE SHOP", "-1.00", "", ""],
  ]);
  const byLabel = rowsTable("label", rows);
  assert.equal(text(head(byLabel)[4]), "Category");
  assert.equal(cells(body(byLabel)[0])[4], "Food");
  assert.equal((body(byLabel)[0].children[3] as any).className, "num");
});

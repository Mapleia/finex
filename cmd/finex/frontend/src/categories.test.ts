import { test } from "node:test";
import assert from "node:assert/strict";
import { mount, show } from "./categories.ts";
import { FakeEl, install } from "./dev/fakedom.ts";
import type { GoApp } from "./api.d.ts";

// loaded mounts the two sections on a fake Go app that has these categories and labels, and shows them.
async function loaded(categories: string[], labels: string[] = []) {
  install();
  const use = (Name: string) => ({ Name, Rows: 4, Rules: 1, Exported: 2 });
  const app = { CategoryUsage: async () => categories.map(use), LabelUsage: async () => labels.map(use) } as unknown as GoApp;
  const cat = new FakeEl("section"), lab = new FakeEl("section");
  mount(cat as unknown as HTMLElement, lab as unknown as HTMLElement, app);
  await show();
  return { cat, lab };
}

test("every category gets View, Rename and Delete, except Transfer, which is built in and only gets View", async () => {
  const { cat } = await loaded(["Food", "Transfer"]);
  for (const name of ["Food", "Transfer"]) assert.ok(cat.find(`View rows with category ${name}`), `View ${name}`);
  assert.ok(cat.find("Rename category Food"));
  assert.ok(cat.find("Delete category Food"));
  assert.equal(cat.find("Rename category Transfer"), undefined);
  assert.equal(cat.find("Delete category Transfer"), undefined);
});

test("an empty category list says so and still offers the add row", async () => {
  const { cat } = await loaded([]);
  assert.ok(cat.find("Add"));
  assert.match(JSON.stringify(cat, (k, v) => (k === "listeners" ? undefined : v)), /No categories yet/);
});

test("every label gets View and Delete", async () => {
  const { lab } = await loaded([], ["Home"]);
  assert.ok(lab.find("View rows with label Home"));
  assert.ok(lab.find("Delete label Home"));
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { chipField, pickField } from "./chips.ts";
import { FakeEl, install } from "./dev/fakedom.ts";

test("the category field's × empties it in one click and reports the change", () => {
  install();
  let changes = 0;
  const f = pickField({ id: "cat", label: "category", rank: () => [], onChange: () => changes++ });
  f.input.value = "Groceries";
  (f.root as unknown as FakeEl).find("Clear category").dispatch("click");
  assert.equal(f.input.value, "");
  assert.equal(changes, 1);
});

test("the labels field's × removes every chip and any typed text in one click", () => {
  install();
  let changes = 0;
  const f = chipField({ id: "lab", known: () => [], onChange: () => changes++ });
  f.set(["Rent", "Home"]);
  f.input.value = "half-typed";
  (f.root as unknown as FakeEl).find("Clear labels").dispatch("click");
  assert.deepEqual(f.values(), []);
  assert.equal(f.input.value, "");
  assert.equal(changes, 1);
});

test("clearing with × opens the suggestions straight away, without refocusing", () => {
  install();
  const cat = pickField({ id: "cat", label: "category", rank: () => ["Food", "Rent"], onChange: () => {} });
  cat.input.value = "Food";
  (cat.root as unknown as FakeEl).find("Clear category").dispatch("click");
  const catList = (cat.root as unknown as FakeEl).children[1] as FakeEl;
  assert.equal(catList.hidden, false);
  assert.equal(catList.children.length, 2);

  const lab = chipField({ id: "lab", known: () => ["Home", "Weekly"], onChange: () => {} });
  lab.set(["Home"]);
  (lab.root as unknown as FakeEl).find("Clear labels").dispatch("click");
  const labList = (lab.root as unknown as FakeEl).children[1] as FakeEl;
  assert.equal(labList.hidden, false);
  assert.equal(labList.children.length, 2);
});

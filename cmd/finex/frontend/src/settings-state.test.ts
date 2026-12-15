import { test } from "node:test";
import assert from "node:assert/strict";
import { startOverQuestion, startedOver, resetExportsText, exportsReset } from "./settings-state.ts";

const dir = "C:\\Users\\sample\\AppData\\Local\\finex\\backups";

test("startOverQuestion names the backup folder and what is emptied", () => {
  assert.equal(startOverQuestion(dir),
    "Start over? finex first copies everything to C:\\Users\\sample\\AppData\\Local\\finex\\backups\\finex-reset-<date and time>.db. Then accounts, categories, statements, pairs and export history are emptied.");
});

test("startedOver names the backup path", () => {
  assert.equal(startedOver(`${dir}\\finex-reset-20261130-101500.db`),
    "Backed up to C:\\Users\\sample\\AppData\\Local\\finex\\backups\\finex-reset-20261130-101500.db. finex is empty.");
});

test("resetExportsText names the backup folder and the four effects", () => {
  const t = resetExportsText(dir);
  assert.equal(t.question, "Reset export history? finex forgets that any row was exported.");
  assert.equal(t.effects.length, 4);
  assert.match(t.effects[0], /next import file of every wallet starts from its first row/);
  assert.match(t.effects[1], /editable again/);
  assert.match(t.effects[2], /saved export that isn't confirmed is dropped/);
  assert.match(t.effects[3], /backups\\finex-before-export-reset-<date and time>\.db/);
});

test("exportsReset names the backup path", () => {
  assert.equal(exportsReset("C:\\b\\x.db"), "Export history reset. Backed up to C:\\b\\x.db.");
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { startOverQuestion, startedOver } from "./settings-state.ts";

const dir = "C:\\Users\\sample\\AppData\\Local\\finex\\backups";

test("startOverQuestion names the backup folder and what is emptied", () => {
  assert.equal(startOverQuestion(dir),
    "Start over? finex first copies everything to C:\\Users\\sample\\AppData\\Local\\finex\\backups\\finex-reset-<date and time>.db. Then accounts, categories, statements, pairs and export history are emptied.");
});

test("startOverQuestion joins the folder and backup name with one backslash, and no control character", () => {
  const q = startOverQuestion(dir);
  assert.ok(q.includes("backups\\finex-reset-"));
  assert.ok(!/[\x00-\x08\x0b-\x1f]/.test(q), "control character in the question");
});

test("startedOver names the backup path", () => {
  assert.equal(startedOver(`${dir}\\finex-reset-20261130-101500.db`),
    "Backed up to C:\\Users\\sample\\AppData\\Local\\finex\\backups\\finex-reset-20261130-101500.db. finex is empty.");
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { confirmBox, confirmDialog, infoDialog } from "./confirm.ts";
import { FakeDialog, FakeEl, install } from "./dev/fakedom.ts";

function setup(over: Record<string, unknown> = {}) {
  install();
  const opener = new FakeEl("button");
  const confirmed: string[] = [];
  const c = confirmBox({ label: "Unpair X", opener: opener as any, body: ["Sure?"], action: "Unpair",
    onConfirm: () => confirmed.push("go"), ...over });
  return { c, opener, box: c.box as unknown as FakeEl, confirmed, active: () => (globalThis as any).document.activeElement };
}

test("a confirm starts closed, and open shows it with focus on Cancel", () => {
  const { c, opener, box, active } = setup();
  assert.equal(box.hidden, true);
  assert.equal(opener.attrs["aria-expanded"], "false");
  c.open();
  assert.equal(box.hidden, false);
  assert.equal(opener.attrs["aria-expanded"], "true");
  assert.equal(active(), box.find("Cancel"));
  assert.equal(box.attrs["aria-label"], "Unpair X");
});

test("Cancel closes the confirm and gives focus back to the opener", () => {
  const { c, opener, box, active, confirmed } = setup();
  c.open();
  box.find("Cancel").dispatch("click");
  assert.equal(box.hidden, true);
  assert.equal(active(), opener);
  assert.deepEqual(confirmed, []);
});

test("Escape closes the confirm and gives focus back to the opener; other keys don't", () => {
  const { c, opener, box, active } = setup();
  c.open();
  box.dispatch("keydown", { key: "Enter" });
  assert.equal(box.hidden, false);
  box.dispatch("keydown", { key: "Escape" });
  assert.equal(box.hidden, true);
  assert.equal(active(), opener);
});

test("the confirming button runs onConfirm and leaves closing to it", () => {
  const { c, box, confirmed } = setup();
  c.open();
  box.find("Unpair").dispatch("click");
  assert.deepEqual(confirmed, ["go"]);
  assert.equal(box.hidden, false);
});

test("hideOpener hides the opener while open, and close(false) leaves focus alone", () => {
  const { c, opener, box, active } = setup({ hideOpener: true });
  c.open();
  assert.equal(opener.hidden, true);
  const before = active();
  c.close(false);
  assert.equal(opener.hidden, false);
  assert.equal(box.hidden, true);
  assert.equal(active(), before);
});

test("a host is shown and hidden in place of the box", () => {
  const host = new FakeEl("tr");
  const { c, box } = setup({ host });
  assert.equal(host.hidden, true);
  c.open();
  assert.equal(host.hidden, false);
  assert.equal(box.hidden, false); // the box itself is never hidden
  c.close();
  assert.equal(host.hidden, true);
});

test("cancel renames the dismissing button", () => {
  const { box } = setup({ cancel: "Keep" });
  assert.ok(box.find("Keep"));
});

function dialogSetup() {
  install();
  const opener = new FakeEl("button");
  const ran: string[] = [];
  const d = confirmDialog({ label: "Start over", opener: opener as any, body: ["Sure?"], action: "Start over", onConfirm: () => ran.push("go") });
  const dialog = d.dialog as unknown as FakeDialog;
  return { d, opener, dialog, ran, active: () => (globalThis as any).document.activeElement };
}

test("a dialog opens modally, titled, with focus on Cancel and a red confirm button", () => {
  const { d, dialog, active } = dialogSetup();
  assert.equal(dialog.open, false);
  d.open();
  assert.equal(dialog.open, true);
  assert.equal(active(), dialog.find("Cancel"));
  assert.equal((dialog.find("Start over") as any).className, "danger");
  const title = dialog.children[0] as FakeEl;
  assert.equal(title.textContent, "Start over");
  assert.equal(dialog.attrs["aria-labelledby"], (title as any).id);
});

test("the dialog's confirm button runs the action and leaves closing to it", () => {
  const { d, dialog, ran } = dialogSetup();
  d.open();
  dialog.find("Start over").dispatch("click");
  assert.deepEqual(ran, ["go"]);
  assert.equal(dialog.open, true);
});

test("Cancel closes the dialog without the action and focus returns to the opener; so does Escape", () => {
  const { d, dialog, opener, ran, active } = dialogSetup();
  d.open();
  dialog.find("Cancel").dispatch("click");
  assert.equal(dialog.open, false);
  assert.equal(active(), opener);
  d.open();
  dialog.close(); // what the browser does for Escape
  assert.equal(active(), opener);
  assert.deepEqual(ran, []);
});

test("close(false) closes the dialog and leaves focus alone", () => {
  const { d, dialog, active } = dialogSetup();
  d.open();
  const before = active();
  d.close(false);
  assert.equal(dialog.open, false);
  assert.equal(active(), before);
});

test("an info dialog is titled, wide, scrolls its body, and has only Close, focused first; Close returns focus to the opener", () => {
  install();
  const opener = new FakeEl("button");
  const d = infoDialog({ label: "Food: 3 rows", opener: opener as any, body: ["rows"] });
  const dialog = d.dialog as unknown as FakeDialog;
  d.open();
  assert.equal(dialog.open, true);
  assert.equal((dialog as any).className, "dialog wide");
  assert.equal((dialog.children[0] as FakeEl).textContent, "Food: 3 rows");
  assert.equal((dialog.children[1] as any).className, "dialog-scroll");
  assert.equal((globalThis as any).document.activeElement, dialog.find("Close"));
  assert.equal(dialog.find("Cancel"), undefined);
  dialog.find("Close").dispatch("click");
  assert.equal(dialog.open, false);
  assert.equal((globalThis as any).document.activeElement, opener);
});

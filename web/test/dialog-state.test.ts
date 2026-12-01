// V0.app-state-renders: the desktop's dialogs and their targets are one reducer; each open names its targets in the
// same step.
import { test } from "node:test";
import assert from "node:assert/strict";
import { dialogReducer, initialDialogs } from "../src/dialog-state.ts";

test("a link's page is where Settings opens; New thread, Changes and Settings open with no targets", () => {
  const s = initialDialogs("providers");
  assert.equal(s.dialog, null);
  assert.deepEqual(s.settingsAt, { page: "providers" });
  assert.equal(dialogReducer(s, { type: "open", dialog: "settings" }).settingsAt, s.settingsAt, "Settings opens where it was");
  assert.equal(dialogReducer(s, { type: "open", dialog: "new" }).dialog, "new");
});

test("Snooze, the picker and the handover open with their targets in one step", () => {
  let s = initialDialogs(null);
  s = dialogReducer(s, { type: "snooze", ids: ["t1", "t2"] });
  assert.equal(s.dialog, "snooze");
  assert.deepEqual(s.snoozeTargets, ["t1", "t2"]);
  s = dialogReducer(s, { type: "picker", ids: ["t3"] });
  assert.equal(s.dialog, "picker");
  assert.deepEqual(s.pickIds, ["t3"]);
  s = dialogReducer(s, { type: "handover", id: "t4", all: true });
  assert.deepEqual([s.dialog, s.handoverId, s.handoverAll], ["handover", "t4", true]);
});

test("closing keeps the targets (Snooze's pick still reads them) but not Hand over all", () => {
  let s = dialogReducer(initialDialogs(null), { type: "snooze", ids: ["t1"] });
  s = dialogReducer(s, { type: "close" });
  assert.equal(s.dialog, null);
  assert.deepEqual(s.snoozeTargets, ["t1"]);
  s = dialogReducer(dialogReducer(s, { type: "handover", id: "t2", all: true }), { type: "close" });
  assert.equal(s.handoverAll, false);
  s = dialogReducer(s, { type: "handover", id: "t2", all: false });
  assert.equal(s.handoverAll, false, "a handover from the menu is never the last one's Hand over all");
});

test("Settings opens on a page; moving within it keeps it open", () => {
  let s = dialogReducer(initialDialogs(null), { type: "settings", at: { page: "projects", sub: "p1" } });
  assert.equal(s.dialog, "settings");
  s = dialogReducer(s, { type: "settingsAt", at: { page: "projects" } });
  assert.deepEqual([s.dialog, s.settingsAt], ["settings", { page: "projects" }]);
});

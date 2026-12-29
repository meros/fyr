// V0.ux-shell-routing-scope (amends V0.app-state-renders): unit tests for the single modal stack
// (`new`, `snooze`, `picker`, `handover`, `folderPicker`, `confirm`, `merge`).
import { test } from "node:test";
import assert from "node:assert/strict";
import { initialModalStack, modalStackReducer, topModal } from "../src/app/dialog-state.ts";

test("base modals (new, snooze, picker, handover) replace each other with their targets in one step", () => {
  let s = initialModalStack();
  assert.equal(topModal(s), null);

  s = modalStackReducer(s, { type: "push", entry: { kind: "new" } });
  assert.equal(topModal(s)?.kind, "new");

  s = modalStackReducer(s, { type: "push", entry: { kind: "snooze", ids: ["t1", "t2"] } });
  assert.equal(s.stack.length, 1);
  assert.deepEqual(topModal(s), { kind: "snooze", id: 2, ids: ["t1", "t2"] });

  s = modalStackReducer(s, { type: "push", entry: { kind: "picker", ids: ["t3"] } });
  assert.equal(s.stack.length, 1);
  assert.deepEqual(topModal(s), { kind: "picker", id: 3, ids: ["t3"] });

  s = modalStackReducer(s, { type: "push", entry: { kind: "handover", threadId: "t4", start: "all" } });
  assert.equal(s.stack.length, 1);
  assert.deepEqual(topModal(s), { kind: "handover", id: 4, threadId: "t4", start: "all" });
});

test("folderPicker, confirm, and merge stack over base modals and pop in LIFO order", () => {
  let s = initialModalStack();
  s = modalStackReducer(s, { type: "push", entry: { kind: "new" } });
  s = modalStackReducer(s, { type: "push", entry: { kind: "folderPicker", options: { title: "Pick" }, resolve: () => {} } });
  s = modalStackReducer(s, { type: "push", entry: { kind: "confirm", ask: { title: "Sure?", confirm: "Yes" }, resolve: () => {} } });
  assert.deepEqual(s.stack.map((m) => m.kind), ["new", "folderPicker", "confirm"]);
  assert.equal(topModal(s)?.kind, "confirm");

  s = modalStackReducer(s, { type: "pop" });
  assert.deepEqual(s.stack.map((m) => m.kind), ["new", "folderPicker"]);
  assert.equal(topModal(s)?.kind, "folderPicker");

  s = modalStackReducer(s, { type: "pop" });
  assert.deepEqual(s.stack.map((m) => m.kind), ["new"]);
  assert.equal(topModal(s)?.kind, "new");

  s = modalStackReducer(s, { type: "pop" });
  assert.equal(topModal(s), null);
});

test("pushing a second overlay of the same kind replaces only that kind; remove by id and removeKind work", () => {
  let s = initialModalStack();
  s = modalStackReducer(s, { type: "push", entry: { kind: "new" } });
  s = modalStackReducer(s, { type: "push", entry: { kind: "merge", ask: { number: 1, run: async () => null }, resolve: () => {} } });
  s = modalStackReducer(s, { type: "push", entry: { kind: "merge", ask: { number: 2, run: async () => null }, resolve: () => {} } });
  assert.deepEqual(s.stack.map((m) => m.kind), ["new", "merge"]);
  const top = topModal(s);
  assert.ok(top && top.kind === "merge" && top.ask.number === 2);

  s = modalStackReducer(s, { type: "remove", id: top.id });
  assert.deepEqual(s.stack.map((m) => m.kind), ["new"]);

  s = modalStackReducer(s, { type: "removeKind", kind: "new" });
  assert.equal(s.stack.length, 0);
});

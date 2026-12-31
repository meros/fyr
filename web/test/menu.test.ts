// SPEC 0.5 V0.31: Fyr's own right-click menu, chosen by where the click lands.
import { test } from "node:test";
import assert from "node:assert/strict";
import { anchorMoved, entryForKey, flatMenuItems, menuFor, settleDoneEntry, threadMenu, type MenuEntry } from "../src/ui/menu.ts";
import { thread } from "./helpers.ts";

const labels = (m: MenuEntry[]) => m.map((x) => ("sep" in x ? "—" : "more" in x ? (x.label ?? "More…") : x.label));
const allLabels = (m: MenuEntry[]) => flatMenuItems(m).map((x) => x.label);

test("a thread row gets primary actions upfront and folds rare actions under More…", () => {
  const t = thread("t1", "seen", "seen");
  assert.deepEqual(labels(threadMenu(t)), ["Open", "—", "Pin", "Settle", "Snooze…", "—", "Project…", "Change model or provider…", "—", "More…"]);
  assert.deepEqual(allLabels(threadMenu(t)), ["Open", "Pin", "Settle", "Snooze…", "Project…", "Change model or provider…", "Settle when done", "Put on hold", "Mark unseen", "Turn on live view", "Make it a workspace…", "Regenerate title", "Copy link", "Archive"]);
  // The keys shown are the ones the open menu acts on (including keys inside More…).
  const keys = flatMenuItems(threadMenu(t)).flatMap((e) => (e.key ? [e.key] : []));
  assert.deepEqual(keys, ["e", "s", "p", "u", "#"]);
  assert.equal(entryForKey(threadMenu(t), "#")?.id, "archive");
  assert.equal(entryForKey(threadMenu(t), "x"), undefined);
});

test("the menu follows the thread's state", () => {
  const settled = thread("t2", "settled", "settled", { settledAt: "2026-01-01T00:00:00Z" });
  assert.ok(labels(threadMenu(settled)).includes("Unsettle"));
  const running = thread("t3", "working", "working", { running: true });
  assert.ok(allLabels(threadMenu(running)).includes("Stop run"));
  const snoozed = thread("t4", "snoozed", "snoozed", { view: { snoozeUntil: "2099-01-01T00:00:00Z" } });
  assert.ok(labels(threadMenu(snoozed)).includes("Unsnooze"));
});

// V0.104: the owner pins and unpins from the menu.
test("a pinned thread offers Unpin", () => {
  const t = thread("t6", "working", "working", { pinnedAt: "2026-11-16T10:00:00Z" });
  const m = labels(threadMenu(t));
  assert.ok(m.includes("Unpin") && !m.includes("Pin"));
});

test("an action the host says is unavailable is disabled with its reason", () => {
  const t = thread("t5", "asking", "needs", { unavailable: { "thread.settle": "A question is open" } });
  const settle = flatMenuItems(threadMenu(t)).find((x) => x.id === "settle");
  assert.ok(settle);
  assert.equal(settle.disabled, "A question is open");
});

test("the target decides the menu", () => {
  assert.equal(menuFor({ kind: "editable" }), null, "text fields keep the browser menu");
  assert.deepEqual(menuFor({ kind: "none" }), [], "elsewhere: nothing opens");
  assert.deepEqual(labels(menuFor({ kind: "text", selection: "hej" })!), ["Copy"]);
  assert.deepEqual(labels(menuFor({ kind: "link", href: "https://x.y" })!), ["Open link", "Copy link"]);
  assert.deepEqual(labels(menuFor({ kind: "link", href: "https://x.y", selection: "x" })!), ["Copy", "—", "Open link", "Copy link"]);
  assert.deepEqual(labels(menuFor({ kind: "image", src: "/api/attachments/a" })!), ["Open image"]);
});

// SPEC 0.5 V0.36: a merged PR can be dismissed from the menu; an open one is not offered.
test("Dismiss PR for a merged PR only", () => {
  const merged = thread("t6", "seen", "seen", { pr: { url: "u", number: 15, state: "MERGED" } });
  assert.ok(allLabels(threadMenu(merged)).includes("Dismiss PR"));
  const open = thread("t7", "seen", "seen", { pr: { url: "u", number: 16, state: "OPEN" } });
  assert.ok(!allLabels(threadMenu(open)).includes("Dismiss PR"));
});

// V0.31, V0.106: Settle is in a row's menu in every state the host allows it, and a scroll elsewhere (the open thread
// following its run) does not close the menu under the pointer.
test("Settle is offered for a row in each state, with the row's own id", () => {
  const settleOf = (t: ReturnType<typeof thread>) => flatMenuItems(threadMenu(t)).find((x) => x.id === "settle");
  for (const t of [
    thread("t_idle", "seen", "seen"),
    thread("t_run", "working", "working", { running: true }),
    thread("t_done", "done", "needs"),
    thread("t_fail", "failed", "needs"),
    thread("t_pin", "seen", "seen", { pinnedAt: "2026-11-16T10:00:00Z" }),
    thread("t_snz", "snoozed", "snoozed", { view: { snoozeUntil: "2099-01-01T00:00:00Z" } }),
  ]) {
    const s = settleOf(t);
    assert.ok(s, `${t.id}: no Settle`);
    assert.equal(s.disabled, undefined, `${t.id}: Settle disabled`);
  }
  const asking = thread("t_ask", "asking", "needs", { unavailable: { "thread.settle": "A question is open" } });
  assert.equal(settleOf(asking)?.disabled, "A question is open");
});

test("a scroll closes the menu only when it moves what the menu was opened on", () => {
  assert.equal(anchorMoved(120, 120), false, "the open thread scrolled; the row stayed");
  assert.equal(anchorMoved(120, 121), false, "subpixel jitter");
  assert.equal(anchorMoved(120, 80), true, "the list scrolled the row away");
  assert.equal(anchorMoved(null, 80), true, "no anchor: any scroll closes, as before");
  assert.equal(anchorMoved(120, null), false, "the row re-rendered; the menu still acts on the thread's id");
});

// V0.203: Settle says what it does, and the wait is its own entry that can be taken back.
test("Settle and Settle when done are separate, explicit entries", () => {
  const running = thread("r", "working", "working", { running: true });
  assert.ok(labels(threadMenu(running)).includes("Settle and stop run"));
  assert.ok(allLabels(threadMenu(running)).includes("Settle when done"));
  const pr = thread("p", "seen", "seen", { pr: { url: "u", number: 1, state: "OPEN" } });
  assert.ok(labels(threadMenu(pr)).includes("Settle"));
  const armed = thread("a", "working", "working", { running: true, settleWhenDone: true });
  assert.equal(settleDoneEntry(armed).action, "thread.unsettle");
  assert.ok(labels(threadMenu(armed)).includes("Cancel settle when done"));
  assert.ok(!allLabels(threadMenu(thread("s", "settled", "settled", { settledAt: "2026-01-01T00:00:00Z" }))).includes("Settle when done"));
});

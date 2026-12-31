// V0.hold-and-stopped: threads on hold are one group per holder in Moving, Finished holds only what an agent delivered,
// and no bulk settle takes what is on hold or stopped.
import { test } from "node:test";
import assert from "node:assert/strict";
import { threadActions } from "../src/features/thread/actions.ts";
import { describeApproval } from "../src/features/thread/approvals.ts";
import { callLabel } from "../src/features/thread/conversation/tools.ts";
import { glyphOf } from "../src/ui/glyph.ts";
import { homeRunning } from "../src/features/inbox/home.ts";
import { resumeHeld } from "../src/features/snooze-quiet/hold.ts";
import { bulkSettle, bulkSettleText, finishedToSettle, sectionOf, sections, selectAllIds, sweptUnread } from "../src/features/inbox/inbox-order.ts";
import { inboxSectionView } from "../src/features/inbox/inbox-sections.ts";
import { stateChip, stateLine } from "../src/features/inbox/rows.ts";
import { workingLine } from "../src/features/thread/tasks.ts";
import type { Thread, ThreadDTO } from "../src/state/types/thread.ts";
import { thread } from "./helpers.ts";

const at = (m: number) => `2026-11-16T09:${String(m).padStart(2, "0")}:00Z`;
const held = (id: string, m: number, hold: Partial<NonNullable<ThreadDTO["hold"]>> = {}, extra: Partial<ThreadDTO> = {}): Thread =>
  thread(id, "waiting", "working", {
    activityAt: at(m),
    hold: { at: at(m), by: "agent", from: "t_lead", fromTitle: "Lead", why: "one at a time", ...hold },
    attention: { state: "waiting", section: "working", group: "hold", kind: "hold", reason: "On hold by Lead: one at a time" },
    ...extra,
  });
const stopped = (id: string, state: "done" | "seen" = "seen") => thread(id, state, "seen", { attention: { state, section: "seen", reason: "", group: "stopped" } });
const byId = (...ts: Thread[]) => Object.fromEntries(ts.map((t) => [t.id, t]));
const ids = (ts: Thread[]) => ts.map((t) => t.id);

test("a stopped thread is in Stopped, a delivered one in Finished; an older host sends no group and changes nothing", () => {
  assert.equal(sectionOf(stopped("a")), "stopped");
  assert.equal(sectionOf(thread("b", "seen", "seen")), "seen");
  const sec = sections(byId(stopped("s"), stopped("u", "done"), thread("f", "done", "seen")));
  assert.deepEqual(ids(sec.stopped), ["u", "s"], "unread first, as in Finished");
  assert.deepEqual(ids(sec.seen), ["f"]);
});

test("the holds are last in Moving, each holder's together under one line with its Resume all", () => {
  const sec = sections(
    byId(
      held("h1", 1),
      held("own", 2, { by: "owner", from: "", fromTitle: "", why: "" }),
      held("h2", 3, {}, { unavailable: { "thread.resume": "Not on hold" } }),
      held("self", 4, { from: "self", fromTitle: "Self" }),
      thread("w", "working", "working", { running: true, runStartedAt: at(9) }),
    ),
  );
  assert.deepEqual(ids(sec.working), ["w", "own", "self", "h1", "h2"]);
  const view = inboxSectionView({ key: "working", sec, rows: sec, open: { working: true }, expanded: {}, guest: null, queue: [], ordering: false, now: Date.parse(at(10)), phone: false });
  assert.deepEqual(view.holds, {
    own: { label: "On hold · 2 threads", ids: ["own", "self"] },
    h1: { label: "On hold by Lead · 2 threads", ids: ["h1"] },
  });
  assert.equal(view.hint, "4 on hold", "a hold is not counted as a wait");
});

test("no bulk settle takes a thread on hold; a sweep leaves Stopped too, the owner's own pick takes it", () => {
  const ts = [held("h", 1), stopped("s"), thread("f", "seen", "seen")];
  assert.deepEqual(bulkSettle(ts, true), { ids: ["f"], kept: 0, unread: 0, running: 0, held: 1, stopped: 1 });
  assert.deepEqual(bulkSettle(ts), { ids: ["s", "f"], kept: 0, unread: 0, running: 0, held: 1, stopped: 0 });
  assert.deepEqual(selectAllIds(ts), ["f"]);
  assert.equal(sweptUnread([stopped("u", "done"), thread("x", "done", "seen")], new Set()), 1, "the toast names Finished's unread only");
  assert.deepEqual(finishedToSettle(sections(byId(...ts)).seen).ids, ["f"]);
  assert.equal(bulkSettleText(2, 0, 0, 0, 12), "Settled 2 threads; 12 on hold");
  assert.equal(bulkSettleText(0, 0, 0, 0, 0, 1), "Nothing settled; 1 stopped thread kept");
  assert.equal(bulkSettleText(3, 1, 2, 0, 0, 4), "Settled 3 threads; 1 pinned, 2 unread and 4 stopped threads kept");
});

test("the words: On hold with who and why, Stopped never says Finished", () => {
  const h = held("h", 1);
  assert.deepEqual(stateChip(h), { word: "On hold", why: "On hold by Lead: one at a time" });
  assert.equal(workingLine(h), "one at a time", "the line above the group names the holder");
  assert.equal(glyphOf(h), "hold");
  assert.equal(stateChip(stopped("s")).word, "Stopped");
  assert.equal(stateLine(stopped("s", "done")), "Stopped, unread");
  assert.equal(stateLine(thread("f", "done", "seen")), "Finished, unread");
});

test("the home page does not count a held thread as moving", () => {
  assert.deepEqual(ids(homeRunning([held("h", 1), thread("w", "working", "working", { running: true })])), ["w"]);
});

test("a held thread offers Resume, an open one Put on hold, a settled one neither", () => {
  const has = (t: Thread) => threadActions(t, "row").flatMap((a) => (a.id === "hold" || a.id === "resume" ? [a.id] : []));
  assert.deepEqual(has(held("h", 1)), ["resume"]);
  assert.deepEqual(has(stopped("s")), ["hold"]);
  assert.deepEqual(has(thread("d", "settled", "settled", { settledAt: at(1) })), []);
});

test("Resume all says how many went on; a refusal keeps its own toast", async () => {
  const said: string[] = [];
  const cmds = (took: number) => ({ run: () => Promise.resolve(took), notify: (s: string) => void said.push(s) });
  await resumeHeld(cmds(2), ["a", "b"]);
  await resumeHeld(cmds(1), ["a", "b"]);
  assert.deepEqual(said, ["Resumed 2 threads"]);
});

test("thread_hold reads in words, in the log and on an approval", () => {
  assert.equal(callLabel("mcp__fyr__thread_hold", { goal: true, why: "x" }, ""), "Put the goal's threads on hold");
  assert.equal(callLabel("mcp__fyr__thread_hold", { threads: ["t_1", "t_2"], resume: true }, ""), "Resumed 2 threads");
  assert.equal(callLabel("mcp__fyr__thread_hold", { why: "x" }, ""), "Put this thread on hold");
  const a = describeApproval({ tool: "mcp__fyr__thread_hold", input: { goal: true, why: "the host is busy" } });
  assert.equal(a.label, "Put on hold");
  assert.equal(a.subject, "the host is busy");
});

// V0.event-store: a timeline grows by appending, only the timelines opened last stay in memory, and the conversation is
// built from the new events only.
import { test } from "node:test";
import assert from "node:assert/strict";
import { EVENTS_KEPT, initialStore, liveEvent, mergeEvents, mergeSeq, openTimeline, resumeSeq, setConn } from "../src/state/store.ts";
import { buildConversation, conversationCache } from "../src/features/thread/conversation.ts";
import type { FyrEvent } from "../src/state/types/events.ts";

const at = (n: number) => new Date(1_700_000_000_000 + n * 1000).toISOString();
const e = (seq: number, subject = "h/a", text = String(seq)): FyrEvent => ({ seq, at: at(seq), subject, type: "user", data: { text } });
const seqs = (l: FyrEvent[] | undefined) => (l ?? []).map((x) => x.seq);

test("events newer than the last append in order and keep every earlier event as it was", () => {
  const cur = [e(1), e(2)];
  const next = mergeSeq(cur, [e(3), e(4)]);
  assert.deepEqual(seqs(next), [1, 2, 3, 4]);
  assert.equal(next[0], cur[0]);
  assert.equal(next[1], cur[1]);
  assert.deepEqual(seqs(cur), [1, 2], "the old array is not changed");
  assert.equal(mergeSeq(cur, []), cur, "nothing new: the same array");
});

test("events out of order or already there are merged by seq; the newer copy of a seq wins", () => {
  assert.deepEqual(seqs(mergeSeq([e(1), e(4)], [e(3), e(2)])), [1, 2, 3, 4]);
  assert.deepEqual(seqs(mergeSeq([e(1), e(2)], [e(5), e(3)])), [1, 2, 3, 5]);
  const again = mergeSeq([e(1), e(2, "h/a", "old")], [e(2, "h/a", "new")]);
  assert.deepEqual(seqs(again), [1, 2]);
  assert.equal(again[1].type === "user" ? (again[1].data as { text?: string } | undefined)?.text : undefined, "new");
});

test("mergeEvents replaces a timeline, and a live event goes only to a kept one", () => {
  let s = mergeEvents(initialStore(), "h/a", [e(3), e(1), e(2)], true);
  s = liveEvent(s, e(4));
  s = liveEvent(s, e(2));
  assert.deepEqual(seqs(s.events["h/a"]), [1, 2, 3, 4]);
  assert.equal(liveEvent(s, e(9, "h/b")), s, "a thread not kept takes no live event");
  s = mergeEvents(s, "h/a", [], true);
  assert.deepEqual(s.events["h/a"], []);
});

test("only the open thread and the ones opened just before it stay; a dropped one forgets its reconnect point", () => {
  let s = initialStore();
  const ids = Array.from({ length: EVENTS_KEPT + 2 }, (_, i) => `h/t${i}`);
  for (const id of ids) {
    s = openTimeline(s, id);
    s = mergeEvents(s, id, [e(1, id)], true);
  }
  assert.deepEqual(Object.keys(s.events), ids.slice(-EVENTS_KEPT));
  // A reconnect point is kept for a kept timeline only.
  s = setConn(setConn(s, "live"), "offline");
  assert.equal(resumeSeq(s, ids[ids.length - 1]), 1);
  // Opening a kept one again makes it the newest: the oldest kept is the next to go.
  const again = ids[ids.length - EVENTS_KEPT];
  s = openTimeline(s, again);
  assert.equal(Object.keys(s.events).at(-1), again);
  s = openTimeline(s, "h/new");
  assert.equal(s.events[ids[ids.length - EVENTS_KEPT + 1]], undefined);
  assert.equal(s.resumeFrom[ids[ids.length - EVENTS_KEPT + 1]], undefined);
  assert.ok(s.events[again]);
  assert.equal(Object.keys(s.events).length, EVENTS_KEPT - 1, "the new one is not loaded yet; its place is kept for it");
  // Opening the newest again changes nothing.
  const s2 = openTimeline(s, again);
  assert.equal(openTimeline(s2, again), s2);
});

// A timeline with what the builder keeps between events: a held message read later, a tool call and its result, a run.
function timeline(): FyrEvent[] {
  let n = 0;
  const ev = (type: string, data: Record<string, unknown>): FyrEvent => ({ seq: ++n, at: at(n), subject: "h/a", type, data });
  const msg = (content: unknown[], type = "assistant") => ev("msg", { type, parent_tool_use_id: null, message: { content } });
  return [
    ev("user", { text: "Fix it", id: "m1" }),
    ev("message.state", { id: "m1", state: "queued" }),
    ev("run.started", {}),
    ev("message.state", { id: "m1", state: "read" }),
    msg([{ type: "text", text: "Looking." }]),
    msg([{ type: "tool_use", id: "c1", name: "Bash", input: { command: "make test", description: "Run the tests" } }]),
    ev("user", { text: "Also the docs", id: "m2" }),
    msg([{ type: "tool_result", tool_use_id: "c1", content: "ok" }], "user"),
    msg([{ type: "tool_use", id: "c2", name: "Read", input: { file_path: "/x/a.ts" } }]),
    msg([{ type: "tool_result", tool_use_id: "c2", content: "a", is_error: true }], "user"),
    msg([{ type: "text", text: "Done." }]),
    ev("run.ended", { durationMs: 5000 }),
  ];
}

test("a conversation built event by event is the one built whole, after every event", () => {
  const evs = timeline();
  const build = conversationCache();
  let list: FyrEvent[] = [];
  for (const ev of evs) {
    list = mergeSeq(list, [ev]);
    for (const outbox of [undefined, ["m2"], []]) {
      const got = structuredClone(build(list, { outbox }));
      assert.deepEqual(got, buildConversation(list, { outbox }), `after seq ${ev.seq}, outbox ${outbox}`);
    }
  }
});

test("a timeline that changed before its end, or other options, builds again from the start", () => {
  const evs = timeline();
  const build = conversationCache();
  build(evs.slice(0, 6));
  // An older page merged in front: not an append.
  const paged = mergeSeq(evs.slice(3, 8), evs.slice(0, 3));
  assert.deepEqual(structuredClone(build(paged)), buildConversation(paged));
  assert.deepEqual(structuredClone(build(paged, { details: true })), buildConversation(paged, { details: true }));
  assert.deepEqual(structuredClone(build(evs.slice(0, 4))), buildConversation(evs.slice(0, 4)), "a shorter timeline");
});

test("conversationCache preserves structural sharing and never mutates earlier snapshots in place", () => {
  const build = conversationCache();
  let n = 0;
  const ev = (type: string, data: Record<string, unknown>): FyrEvent => ({ seq: ++n, at: at(n), subject: "h/a", type, data });
  const msg = (content: unknown[], type = "assistant", parent: string | null = null) =>
    ev("msg", { type, parent_tool_use_id: parent, message: { content } });

  const e1 = ev("user", { text: "Start", id: "m1" });
  const e2 = ev("message.state", { id: "m1", state: "queued" });
  const e3 = ev("run.started", {});
  const e4 = ev("message.state", { id: "m1", state: "read" });
  const e5 = msg([{ type: "text", text: "Working." }]);
  const e6 = msg([{ type: "tool_use", id: "t1", name: "Task", input: { prompt: "sub" } }]);
  const e7 = msg([{ type: "tool_use", id: "s1", name: "Read", input: { file_path: "/a.ts" } }], "assistant", "t1");
  const e8 = msg([{ type: "tool_result", tool_use_id: "s1", content: "file body" }], "user", "t1");
  const e9 = msg([{ type: "tool_use", id: "t2", name: "Bash", input: { command: "ls" } }]);
  const e10 = msg([{ type: "tool_result", tool_use_id: "t2", content: "ok" }], "user");

  // Snapshot 1: held user message in queued state
  const s1 = build([e1, e2]);
  const u1 = s1[0];
  assert.equal(u1.kind, "user");
  assert.equal(u1.delivery, "queued");

  // Snapshot 2: user message transitions to read -> earlier snapshot must stay "queued"
  const s2 = build([e1, e2, e3, e4, e5, e6]);
  assert.equal(u1.delivery, "queued", "earlier user snapshot was not mutated");
  const text2 = s2.find((x) => x.kind === "assistant");
  const tools2 = s2.find((x) => x.kind === "tools");
  assert.ok(text2 && tools2 && tools2.kind === "tools");
  assert.equal(tools2.calls.length, 1);
  assert.equal(tools2.calls[0].sub.length, 0);

  // Snapshot 3: subagent tool_use + tool_result arrive -> tools2 and its Task call stay untouched; text2 keeps reference
  const s3 = build([e1, e2, e3, e4, e5, e6, e7, e8]);
  assert.equal(tools2.calls[0].sub.length, 0, "earlier Task call sub[] was not mutated");
  assert.equal(tools2.calls[0].subMessages, 0, "earlier Task call subMessages was not mutated");
  const text3 = s3.find((x) => x.kind === "assistant");
  const tools3 = s3.find((x) => x.kind === "tools");
  assert.equal(text3, text2, "unchanged earlier assistant item preserves identity");
  assert.ok(tools3 && tools3.kind === "tools");
  assert.notEqual(tools3, tools2, "updated tools item gets a new object reference");
  assert.notEqual(tools3.calls[0], tools2.calls[0], "updated Task call gets a new object reference");
  assert.equal(tools3.calls[0].subMessages, 2);
  assert.equal(tools3.calls[0].sub[0].kind === "calls" && tools3.calls[0].sub[0].calls[0].done, true);

  // Snapshot 4: second top-level tool_use + tool_result -> tools3 and its calls stay untouched
  const s4 = build([e1, e2, e3, e4, e5, e6, e7, e8, e9]);
  const tools4 = s4.find((x) => x.kind === "tools");
  assert.ok(tools4 && tools4.kind === "tools");
  assert.equal(tools3.calls.length, 1, "earlier tools.calls[] was not mutated on push");
  assert.equal(tools4.calls.length, 2);
  assert.equal(tools4.calls[1].done, false);

  const s5 = build([e1, e2, e3, e4, e5, e6, e7, e8, e9, e10]);
  const tools5 = s5.find((x) => x.kind === "tools");
  assert.ok(tools5 && tools5.kind === "tools");
  assert.equal(tools4.calls[1].done, false, "earlier tool call was not mutated by tool_result");
  assert.equal(tools5.calls[1].done, true);
  assert.equal(tools5.calls[0], tools4.calls[0], "unchanged sibling ToolCall preserves identity");
});

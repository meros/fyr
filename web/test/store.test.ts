import { test } from "node:test";
import assert from "node:assert/strict";
import { applySnapshot, applyThreadPatch, initialStore, lastSeq, resumed, resumeSeq, setConn, setHosts, liveEvent, mergeEvents, newer, stateForCache, upsertThread, bannerDeploy } from "../src/state/store.ts";
import { flatOrder, matchesQuery, sections, unpinned, bulkSettle, bulkSettleText } from "../src/features/inbox/inbox-order.ts";
import { recordUndo, undoCommands, undoKindOf, undoVerb, UNDO_MS } from "../src/state/undo.ts";
import { presetForKey, snoozePresets } from "../src/features/snooze-quiet/snooze.ts";
import { needsThread, snapshot, thread, view, TH } from "./helpers.ts";

const at = (m: number) => new Date(Date.UTC(2026, 10, 14, 9, m)).toISOString();

function snap(threads = [] as ReturnType<typeof thread>[]) {
  return snapshot({ now: at(0), threads });
}

test("upsert places threads into sections by attention.section", () => {
  let s = applySnapshot(initialStore(), snap(), Date.parse(at(0)));
  s = upsertThread(s, thread("a", "asking", "needs"));
  s = upsertThread(s, thread("w", "working", "working", { running: true, runStartedAt: at(1) }));
  s = upsertThread(s, thread("z", "snoozed", "snoozed"));
  s = upsertThread(s, thread("arch", "archived", "archived"));
  const sec = sections(view(s).threads);
  assert.deepEqual(sec.needs.map((t) => t.id), ["a"]);
  assert.deepEqual(sec.working.map((t) => t.id), ["w"]);
  assert.deepEqual(sec.snoozed.map((t) => t.id), ["z"]);
  assert.equal(Object.values(sec).flat().some((t) => t.id === "arch"), false, "archived is hidden");
  // Moving to another section on a later upsert.
  s = upsertThread(s, thread("a", "settled", "settled", { updatedAt: at(5) }));
  const sec2 = sections(view(s).threads);
  assert.deepEqual(sec2.needs, []);
  assert.deepEqual(sec2.settled.map((t) => t.id), ["a"]);
});

// V0.stable-groups: by group (Answer before Unblock), then oldest first inside a group, whatever the state.
test("needs you sorts by group, then oldest first inside the group", () => {
  const ts = [
    needsThread("done-new", "done", "unblock", { activityAt: at(50) }),
    needsThread("blocked", "blocked", "unblock", { activityAt: at(40) }),
    needsThread("ask-old", "asking", "answer", { activityAt: at(1) }),
    needsThread("failed", "failed", "unblock", { activityAt: at(30) }),
    needsThread("ask-new", "asking", "answer", { activityAt: at(20) }),
    needsThread("done-old", "done", "unblock", { activityAt: at(2) }),
  ];
  const sec = sections(view(applySnapshot(initialStore(), snap(ts), 0)).threads);
  assert.deepEqual(sec.needs.map((t) => t.id), ["ask-old", "ask-new", "done-old", "failed", "blocked", "done-new"]);
});

// SPEC V0.205 (4): a thread whose asks are all merge asks sorts below questions, above failures.
test("needs you puts merge asks after questions and before failures", () => {
  const merge = { id: "m", kind: "effect", effect: { action: "pr.merge", args: {} } } as const;
  const ask = { id: "q", kind: "ask" } as const;
  const ts = [
    needsThread("merge-new", "asking", "approve", { activityAt: at(50), decisions: [merge] }),
    needsThread("failed", "failed", "unblock", { activityAt: at(40) }),
    needsThread("question-old", "asking", "answer", { activityAt: at(1), decisions: [ask] }),
    needsThread("both", "asking", "answer", { activityAt: at(2), decisions: [merge, ask] }),
  ];
  const sec = sections(view(applySnapshot(initialStore(), snap(ts), 0)).threads);
  assert.deepEqual(sec.needs.map((t) => t.id), ["question-old", "both", "merge-new", "failed"]);
});

// V0.snoozed-wake-order: Snoozed lists the thread that wakes first on top; "until work is done" after the timed ones
test("snoozed sorts by wake time, earliest first; a snooze until work is done goes last", () => {
  const ts = [
    thread("late", "snoozed", "snoozed", { activityAt: at(50), view: { snoozeUntil: at(40) } }),
    thread("done", "snoozed", "snoozed", { activityAt: at(59), view: { snoozeUntil: at(1), snoozeWhenDone: true } }),
    thread("soon", "snoozed", "snoozed", { activityAt: at(2), view: { snoozeUntil: at(10) } }),
  ];
  const sec = sections(view(applySnapshot(initialStore(), snap(ts), 0)).threads);
  assert.deepEqual(sec.snoozed.map((t) => t.id), ["soon", "late", "done"]);
});

// SPEC 0.5 V0.26, V0.stable-groups: Working sorts by run start, oldest first; seen and settled by newest activity
test("working sorts by runStartedAt (oldest started first); seen and settled by newest activity", () => {
  const ts = [
    thread("w-late", "working", "working", { runStartedAt: at(30), activityAt: at(59) }),
    thread("w-early", "working", "working", { runStartedAt: at(5), activityAt: at(10) }),
    thread("s-old", "seen", "seen", { activityAt: at(1) }),
    thread("s-new", "seen", "seen", { activityAt: at(9) }),
    thread("x-old", "settled", "settled", { activityAt: at(3) }),
    thread("x-new", "settled", "settled", { activityAt: at(8) }),
  ];
  const sec = sections(view(applySnapshot(initialStore(), snap(ts), 0)).threads);
  assert.deepEqual(sec.working.map((t) => t.id), ["w-early", "w-late"]);
  assert.deepEqual(sec.seen.map((t) => t.id), ["s-new", "s-old"]);
  assert.deepEqual(sec.settled.map((t) => t.id), ["x-new", "x-old"]);
  assert.deepEqual(flatOrder(sec), ["s-new", "s-old", "w-early", "w-late", "x-new", "x-old"]);
  assert.deepEqual(flatOrder(sec, { seen: 1 }), ["s-new", "w-early", "w-late", "x-new", "x-old"]);
});

// V0.104: pinned threads sort above every other thread, in the normal order among themselves (section order, then the
// section's own order). They stay in their section's list (counts, badges) and the lists draw them once, on top.
test("pinned threads come first in the flat order and show once", () => {
  const pin = { pinnedAt: at(0) };
  const ts = [
    thread("ask", "asking", "needs", { activityAt: at(5) }),
    thread("ask-pin", "asking", "needs", { activityAt: at(1), ...pin }),
    thread("w-pin", "working", "working", { runStartedAt: at(9), ...pin }),
    thread("w", "working", "working", { runStartedAt: at(20) }),
    thread("s-pin-old", "seen", "seen", { activityAt: at(2), ...pin }),
    thread("s-pin-new", "seen", "seen", { activityAt: at(8), ...pin }),
    thread("s", "seen", "seen", { activityAt: at(30) }),
  ];
  const sec = sections(view(applySnapshot(initialStore(), snap(ts), 0)).threads);
  assert.deepEqual(sec.pinned.map((t) => t.id), ["ask-pin", "s-pin-new", "s-pin-old", "w-pin"]);
  assert.deepEqual(sec.needs.map((t) => t.id), ["ask-pin", "ask"], "a pinned thread still counts in its section");
  assert.deepEqual(unpinned(sec.needs).map((t) => t.id), ["ask"]);
  assert.deepEqual(flatOrder(sec), ["ask-pin", "s-pin-new", "s-pin-old", "w-pin", "ask", "s", "w"]);
  assert.deepEqual(flatOrder(sec, { seen: 0 }), ["ask-pin", "s-pin-new", "s-pin-old", "w-pin", "ask", "w"], "a closed section keeps its pinned rows on top");
});

// SPEC 0.5 V0.26, V0.stable-groups: the Working order is stable, oldest started first; activity never moves a row, a waiting thread sorts by its agents' start
test("working order does not follow activity; waiting threads use the earliest running agent start; id breaks ties", () => {
  const task = (id: string, startedAt: string, status: "running" | "completed" = "running") => ({ id, description: id, status, startedAt });
  const ts = [
    thread("w-b", "working", "working", { runStartedAt: at(10), activityAt: at(11) }),
    thread("w-a", "working", "working", { runStartedAt: at(10), activityAt: at(58) }),
    thread("w-new", "working", "working", { runStartedAt: at(20), activityAt: at(21) }),
    thread("wait", "waiting", "working", { runStartedAt: null, activityAt: at(59), tasks: [task("t1", at(30)), task("t2", at(15)), task("t0", at(1), "completed")] }),
  ];
  let s = applySnapshot(initialStore(), snap(ts), 0);
  assert.deepEqual(sections(view(s).threads).working.map((t) => t.id), ["w-a", "w-b", "wait", "w-new"]);
  // New activity on w-b (a later update) leaves the order as it was.
  s = upsertThread(s, { ...view(s).threads["w-b"], activityAt: at(59), updatedAt: at(59), activity: "Reading app.tsx" });
  assert.deepEqual(sections(view(s).threads).working.map((t) => t.id), ["w-a", "w-b", "wait", "w-new"]);
});

test("an older upsert never overwrites a newer thread; an equal one does (time-driven attention)", () => {
  let s = upsertThread(initialStore(), thread("a", "done", "needs", { updatedAt: at(10) }));
  s = upsertThread(s, thread("a", "working", "working", { updatedAt: at(5) }));
  assert.equal(view(s).threads.a.attention.state, "done");
  s = upsertThread(s, thread("a", "seen", "seen", { updatedAt: at(10) }));
  assert.equal(view(s).threads.a.attention.state, "seen");
});

test("snapshot keeps a newer stream upsert that arrived first, and drops threads it does not list", () => {
  let s = upsertThread(initialStore(), thread("a", "done", "needs", { updatedAt: at(20) }));
  s = upsertThread(s, thread("gone", "seen", "seen"));
  s = applySnapshot(s, snap([thread("a", "working", "working", { updatedAt: at(10) })]), 0);
  assert.equal(view(s).threads.a.attention.state, "done");
  assert.equal(view(s).threads.gone, undefined);
  assert.equal(s.loaded, true);
});

test("events merge by seq; live events only for loaded threads", () => {
  const e = (seq: number, subject = "a") => ({ seq, at: at(seq), subject, type: "user", data: { text: String(seq) } });
  let s = liveEvent(initialStore(), e(1));
  assert.equal(s.events.a, undefined);
  s = mergeEvents(s, "a", [e(3), e(1), e(2)], true);
  s = liveEvent(s, e(2));
  s = liveEvent(s, e(4));
  assert.deepEqual(s.events.a.map((x) => x.seq), [1, 2, 3, 4]);
});

test("undo of settle, archive and snooze sends the inverse within the window", () => {
  const now = 1_000_000;
  for (const [action, inverse] of [
    ["thread.settle", "thread.unsettle"],
    ["thread.archive", "thread.unarchive"],
    ["thread.snooze", "thread.unsnooze"],
  ] as const) {
    const kind = undoKindOf(action)!;
    const u = recordUndo(kind, ["a", "b"], now);
    assert.deepEqual(undoCommands(u, now + 1000), [
      { action: inverse, threadId: "a" },
      { action: inverse, threadId: "b" },
    ]);
    assert.equal(undoCommands(u, now + UNDO_MS), null, "expired after the window");
  }
  assert.equal(undoKindOf("thread.send"), null);
  assert.equal(undoCommands(null, now), null);
  assert.equal(recordUndo("settle", ["a", "b", "c"], now).label, "Settled 3 threads");
});

// SPEC 0.5 V0.67: one snooze list for desktop and phone, each with its time; keys 1–5 pick in the order shown.
test("SPEC 0.5 V0.67: one snooze list, in order, with times", () => {
  const morning = snoozePresets(new Date(2026, 10, 14, 9, 41)); // a Saturday
  assert.deepEqual(morning.map((p) => p.label), ["In 1 hour", "In 3 hours", "This evening", "Tomorrow morning", "Monday morning"]);
  assert.deepEqual(morning.map((p) => p.when), ["10:41", "12:41", "today 18:00", "Sun 06:00", "Mon 06:00"]);
  const late = snoozePresets(new Date(2026, 10, 14, 19, 0));
  assert.deepEqual(late.map((p) => p.label), ["In 1 hour", "In 3 hours", "Tomorrow morning", "Monday morning"]);
  const monday = new Date(2026, 10, 16, 9, 0);
  assert.equal(snoozePresets(monday).at(-1)!.until.getDate(), 23, "on a Monday: next week's Monday");
});

test("SPEC 0.5 V0.67: keys 1–5 pick the preset shown at that place", () => {
  const morning = snoozePresets(new Date(2026, 10, 14, 9, 41));
  assert.equal(presetForKey(morning, "3")?.label, "This evening");
  assert.equal(presetForKey(morning, "5")?.label, "Monday morning");
  const late = snoozePresets(new Date(2026, 10, 14, 19, 0));
  assert.equal(presetForKey(late, "4")?.label, "Monday morning", "without This evening 4 is the last");
  assert.equal(presetForKey(late, "5"), null);
  assert.equal(presetForKey(late, "0"), null);
  assert.equal(presetForKey(late, "x"), null);
});

// API v0: rev decides which copy wins, also when updatedAt says otherwise.
test("upsert keeps the higher rev", () => {
  const base = thread("r1", "done", "needs");
  const a = { ...base, rev: 10, updatedAt: "2026-11-14T10:00:00Z", title: "new" };
  const b = { ...base, rev: 9, updatedAt: "2026-11-14T11:00:00Z", title: "old" };
  assert.equal(newer(a, b), false);
  assert.equal(newer(b, a), true);
});

// SPEC 0.5 V0.38: a thread patch applies only on the copy it was made against;
// otherwise the client asks for the whole thread and shows nothing wrong meanwhile.
test("thread patches apply on the matching rev only", () => {
  const t0 = thread("t1", "working", "working", { rev: 5, title: "a", activity: "Reading x", tasks: [{ id: "k", description: "d", status: "running" }] });
  let s = upsertThread(initialStore(), t0);
  const r = applyThreadPatch(s, { id: "t1", host: TH, rev: 6, base: 5, patch: { rev: 6, activity: null, tasks: [{ id: "k", description: "d", status: "completed" }] } });
  assert.equal(r.needFull, false);
  assert.equal(view(r.store).threads.t1.rev, 6);
  assert.equal(view(r.store).threads.t1.activity, undefined, "a removed field is gone");
  assert.equal(view(r.store).threads.t1.tasks?.[0].status, "completed");
  assert.equal(view(r.store).threads.t1.title, "a");
  const stale = applyThreadPatch(r.store, { id: "t1", host: TH, rev: 9, base: 8, patch: { title: "b" } });
  assert.equal(stale.needFull, true);
  assert.equal(view(stale.store).threads.t1.title, "a", "a patch on another base changes nothing");
  assert.equal(applyThreadPatch(r.store, { id: "nope", host: TH, rev: 1, base: 0, patch: {} }).needFull, true);
});

// review 2026-11-15: events that arrive between a new subscription and conn → live must not hide the gap before them.
test("a reconnect refetches each loaded timeline from where it was when the stream dropped", () => {
  const ev = (seq: number, subject = "a") => ({ seq, subject, type: "agent", at: at(0) }) as unknown as import("../src/state/types/events.ts").FyrEvent;
  let s = applySnapshot(initialStore(), snap([thread("a", "seen", "seen"), thread("b", "seen", "seen")]), Date.parse(at(0)));
  s = setConn(s, "live");
  s = mergeEvents(s, "a", [ev(1), ev(2)], true);
  s = mergeEvents(s, "b", [ev(7, "b")], true);
  s = setConn(s, "offline");
  s = setConn(s, "connecting");
  // Seq 3–4 were missed; 5 arrives on the new stream before the snapshot.
  s = liveEvent(s, ev(5));
  assert.equal(lastSeq(s, "a"), 5);
  s = setConn(s, "live");
  assert.equal(resumeSeq(s, "a"), 2, "the refetch starts before the gap");
  assert.equal(resumeSeq(s, "b"), 7);
  s = resumed(s, "a", 2);
  assert.equal(resumeSeq(s, "a"), 5, "after the refetch the newest seq again");
  assert.equal(resumeSeq(s, "b"), 7);
  // A second drop before b is refetched keeps b's older point.
  s = mergeEvents(s, "b", [ev(9, "b")]);
  s = setConn(s, "offline");
  assert.equal(resumeSeq(s, "b"), 7);
});

// The front's link to a host's stream dropped and was made again while this browser's stream stayed live: the host's
// events in between never reached us, so its loaded timelines refetch from where they stood (a report went missing).
test("a host the front relinked to refetches that host's loaded timelines", () => {
  const ev = (seq: number, subject: string) => ({ seq, subject, type: "agent", at: at(0) }) as unknown as import("../src/state/types/events.ts").FyrEvent;
  const other = "ZZZZ-ZZZZ-ZZZZ-ZZZZ";
  const a = `${TH}/a`;
  const b = `${other}/b`;
  let s = setConn(initialStore(), "live");
  s = setHosts(s, [{ name: "h", online: true, id: TH, since: at(0) } as never, { name: "o", online: true, id: other, since: at(0) } as never]);
  s = mergeEvents(s, a, [ev(1, a), ev(2, a)], true);
  s = mergeEvents(s, b, [ev(3, b)], true);
  const before = s.resync;
  // The same list again (any hosts frame): nothing to refetch.
  s = setHosts(s, s.hostList);
  assert.equal(s.resync, before);
  assert.deepEqual(s.resumeFrom, {});
  s = setHosts(s, [{ name: "h", online: true, id: TH, since: at(1) } as never, { name: "o", online: true, id: other, since: at(0) } as never]);
  assert.equal(s.resync, before + 1, "the open timeline is fetched again");
  assert.equal(resumeSeq(s, a), 2);
  assert.ok(!(b in s.resumeFrom), "another host's timeline is not touched");
  // Events after the relink arrive live; the refetch still starts before the gap.
  s = liveEvent(s, ev(9, a));
  assert.equal(resumeSeq(s, a), 2);
  // A host that comes back from offline is the snapshot reload's (api.ts reachabilityChanged), not this.
  s = setHosts(s, [{ name: "h", online: false, id: TH, since: at(2) } as never, { name: "o", online: true, id: other, since: at(0) } as never]);
  s = setHosts(s, [{ name: "h", online: true, id: TH, since: at(3) } as never, { name: "o", online: true, id: other, since: at(0) } as never]);
  assert.equal(s.resync, before + 1);
});

// review 2026-11-15: the device's copy of the state keeps the host list and the deploy, so an offline start has them.
test("the stored state round-trips hosts and deploy", () => {
  const hosts = [{ name: "front", online: true, id: TH }, { name: "nas", online: false }];
  const live = applySnapshot(initialStore(), snapshot({ now: at(0), threads: [thread("a", "seen", "seen")], hosts, front: { id: TH, name: "front" }, per: { [TH]: { deploy: { phase: "build" } } } }), Date.parse(at(0)));
  const stored = stateForCache(live, at(1));
  const offline = applySnapshot(initialStore(), stored, Date.parse(at(2)));
  assert.deepEqual(offline.hostList.map((h) => h.name), ["front", "nas"]);
  assert.equal(bannerDeploy(offline)?.phase, "build");
  assert.equal(offline.front.name, "front");
  assert.deepEqual(Object.keys(view(offline).threads), ["a"]);
});

// review 2026-11-15: one search match for the desktop list and the phone search (title, project, #PR).
test("matchesQuery finds a thread by title, project or PR number", () => {
  const t = thread("a", "seen", "seen", { title: "Fix Login", project: "web", pr: { number: 42 } as never });
  assert.equal(matchesQuery(t, "login"), true);
  assert.equal(matchesQuery(t, " WEB "), true);
  assert.equal(matchesQuery(t, "#42"), true);
  assert.equal(matchesQuery(t, "#4"), true);
  assert.equal(matchesQuery(t, "api"), false);
  assert.equal(matchesQuery(thread("b", "seen", "seen"), "#"), false, "no PR, no #");
});

// review 2026-11-15: one verb for the undo toast, desktop and phone.
test("undoVerb names the deferred action", () => {
  assert.equal(undoVerb("settle"), "Settled");
  assert.equal(undoVerb("archive"), "Archived");
  assert.equal(undoVerb("snooze"), "Snoozed");
});

// V0.162: a bulk settle skips pinned threads (no settle, no unpin) and says how many it kept.
test("a bulk settle leaves pinned threads out and counts them", () => {
  const pin = { pinnedAt: at(0) };
  const ts = [
    thread("a", "seen", "seen"),
    thread("b", "seen", "seen", pin),
    thread("c", "seen", "seen", { unavailable: { "thread.settle": "Already settled" } }),
    thread("d", "done", "needs"),
  ];
  assert.deepEqual(bulkSettle(ts), { ids: ["a", "d"], kept: 1, unread: 0, running: 0, held: 0, stopped: 0 });
  assert.deepEqual(bulkSettle([ts[1]]), { ids: [], kept: 1, unread: 0, running: 0, held: 0, stopped: 0 });
  assert.equal(bulkSettleText(7, 1), "Settled 7 threads; 1 pinned thread kept");
  assert.equal(bulkSettleText(1, 2), "Settled; 2 pinned threads kept");
  assert.equal(bulkSettleText(0, 1), "Nothing settled; 1 pinned thread kept");
  assert.equal(bulkSettleText(3, 0), "Settled 3 threads");
  // V0.203: a bulk settle never stops a run
  assert.deepEqual(bulkSettle([thread("r", "working", "working", { running: true })]), { ids: [], kept: 0, unread: 0, running: 1, held: 0, stopped: 0 });
  assert.equal(bulkSettleText(2, 0, 0, 1), "Settled 2 threads; 1 still running");
});


test("V0.settle-subgroup: settleGroupToSettle selects only the Settle sub-group and mergedToSettle is gone", async () => {
  const store = (await import("../src/features/inbox/inbox-order.ts")) as Record<string, unknown>;
  assert.equal("mergedToSettle" in store, false, "mergedToSettle must be removed");
  const settleGroupToSettle = store.settleGroupToSettle as (needs: readonly import("../src/state/types/thread.ts").Thread[]) => { ids: string[]; any: boolean };
  const { needsThread, thread } = await import("./helpers.ts");
  const offer = needsThread("s1", "blocked", "settle");
  const offer2 = needsThread("s2", "blocked", "settle");
  const pinned = needsThread("sp", "blocked", "settle", { pinnedAt: "2026-01-01T00:00:00Z" });
  const offline = needsThread("so", "blocked", "settle", { unavailable: { "thread.settle": "host offline" } });
  const answer = needsThread("a1", "asking", "answer");
  const approve = needsThread("p1", "blocked", "approve");
  const unblock = needsThread("u1", "failed", "unblock");
  const seenMerged = thread("m1", "seen", "seen", { pr: { url: "u", number: 1, state: "MERGED" } as never });
  assert.deepEqual(settleGroupToSettle([answer, approve, unblock, seenMerged, offer, offer2, pinned, offline]), { ids: ["s1", "s2", "sp"], any: true });
  assert.deepEqual(settleGroupToSettle([answer, approve, unblock, pinned, offline]), { ids: ["sp"], any: false }); // a pinned or unavailable one alone offers no button
  assert.deepEqual(settleGroupToSettle([answer, approve, unblock, seenMerged]), { ids: [], any: false });
});

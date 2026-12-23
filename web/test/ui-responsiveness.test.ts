// V0.ui-responsiveness: regression tests for selector caching, 15 s tick row stability, hot :has() elimination,
// and still-list animation tracking.
import { test } from "node:test";
import assert from "node:assert/strict";
import { rowClockEqual } from "../src/features/inbox/row-clock.ts";
import { findProject, projectOf, recordOf } from "../src/features/projects/projects.ts";
import { trackArrivals } from "../src/features/inbox/still-list.ts";
import { allThreads, initialStore, upsertThread, upsertThreads } from "../src/state/store.ts";
import { hideQuiet } from "../src/features/snooze-quiet/quiet.ts";
import { inboxThreads } from "../src/features/inbox/archived.ts";
import { asHostId } from "../src/state/hostid.ts";
import type { Project } from "../src/state/types/project.ts";
import type { Thread } from "../src/state/types/thread.ts";
import { cssRules, declaration, filesMatching } from "./source.ts";

function mkThread(overrides: Partial<Thread> = {}): Thread {
  return {
    id: "h1/t1",
    hostId: asHostId("h1"),
    title: "Test thread",
    cwd: "/tmp/app",
    project: "app",
    projectId: "p1",
    profile: "claude",
    model: "claude-opus-5-5",
    createdAt: "2026-12-18T08:00:00Z",
    updatedAt: "2026-12-18T08:00:00Z",
    activityAt: "2026-12-18T08:00:00Z",
    running: false,
    outbox: [],
    decisions: [],
    tasks: [],
    changes: [],
    unavailable: {},
    conduct: { reads: "next-turn" },
    attention: { state: "seen", section: "seen" },
    view: {},
    ...overrides,
  } as Thread;
}

test("rowClockEqual keeps compact Finished/Settled rows stable across 15 s ticks on the same day", () => {
  const t = mkThread({ activityAt: "2026-12-18T08:00:00Z", attention: { state: "seen", section: "seen" } });
  const t0 = Date.parse("2026-12-18T10:00:00Z");
  const t1 = t0 + 15_000;
  assert.equal(rowClockEqual(t, "compact", t0, t1), true);
  assert.equal(rowClockEqual(t, "compact", t0, t0 + 3600_000), true);
});

test("rowClockEqual detects visible relTime changes on needs and working rows", () => {
  const needs = mkThread({ activityAt: "2026-12-18T10:00:00Z", attention: { state: "asking", section: "needs" } });
  const at10s = Date.parse("2026-12-18T10:00:10Z");
  const at25s = Date.parse("2026-12-18T10:00:25Z");
  assert.equal(rowClockEqual(needs, "needs", at10s, at25s), false, "seconds tick visibly under 1 min");
  const at2h00 = Date.parse("2026-12-18T12:00:00Z");
  const at2h15 = Date.parse("2026-12-18T12:00:15Z");
  assert.equal(rowClockEqual(needs, "needs", at2h00, at2h15), true, "hours stay stable across 15 s ticks");

  const working = mkThread({ runStartedAt: "2026-12-18T10:00:00Z", running: true, attention: { state: "working", section: "working" } });
  assert.equal(rowClockEqual(working, "compact", at10s, at25s), false);
  assert.equal(rowClockEqual(working, "compact", at2h00, at2h15), true);
});

test("indexed findProject, recordOf and projectOf resolve linked projects and members in O(1)", () => {
  const m1: Project = { id: "h1/p1", name: "app", hostId: asHostId("h1"), threads: 2 };
  const m2: Project = { id: "h2/p2", name: "app", hostId: asHostId("h2"), threads: 1 };
  const linked: Project = { ...m1, members: [m1, m2] };
  const solo: Project = { id: "h1/p3", name: "docs", hostId: asHostId("h1"), threads: 1 };
  const list = [linked, solo];
  assert.equal(findProject(list, "h1/p1"), linked);
  assert.equal(findProject(list, "h2/p2"), linked);
  assert.equal(findProject(list, "h1/p3"), solo);
  assert.equal(recordOf(list, "h2/p2"), m2);
  assert.equal(projectOf({ projectId: "h2/p2", project: "app" }, list), linked);
  assert.equal(projectOf({ projectId: undefined, project: "docs" }, list), solo);
});

test("trackArrivals preserves object identity when arrival groups do not change", () => {
  const t1 = mkThread({ id: "h1/t1", attention: { state: "working", section: "working" }, runStartedAt: "2026-12-18T09:00:00Z" });
  const t2 = mkThread({ id: "h1/t2", attention: { state: "seen", section: "seen" } });
  const a1 = trackArrivals({}, { [t1.id]: t1, [t2.id]: t2 }, Date.parse("2026-12-18T10:00:00Z"));
  const t1Updated = { ...t1, activity: "Running tests", updatedAt: "2026-12-18T10:01:00Z" };
  const a2 = trackArrivals(a1, { [t1.id]: t1Updated, [t2.id]: t2 }, Date.parse("2026-12-18T10:01:00Z"));
  assert.equal(a2, a1, "unchanged arrival keys return the exact previous map");
});

test("single-host allThreads, hideQuiet and inboxThreads keep referential identity on fast paths", () => {
  let s = initialStore();
  s = upsertThread(s, mkThread({ id: "h1/t1" }));
  const threads = allThreads(s);
  const h1 = asHostId("h1");
  assert.ok(h1);
  assert.equal(threads, s.hosts[h1].threads);
  assert.equal(hideQuiet(threads, false, Date.now()), threads);
  const projects: Project[] = [{ id: "p1", name: "app", threads: 1 }];
  assert.equal(inboxThreads(threads, projects), threads);
});

test("hot CSS paths avoid per-row and root :has() selectors, with explicit classes in their place", () => {
  const sels = cssRules().map((r) => r.selector);
  const none = (re: RegExp, why: string) => assert.deepEqual(sels.filter((x) => re.test(x)), [], why);
  none(/\.one(?:\s|\.|:not\()*:has\(/, "compact inbox rows use explicit classes instead of :has()");
  none(/html:has\(\.m-app\)/, "phone overscroll uses html.is-phone instead of root :has()");
  none(/\.m-app:has\(>\.m-bn\)/, "phone bar spacing uses .m-app.has-bar instead of :has()");
  none(/\.cv:has\(>\.msgw>\.msgcp\)/, "conversation copy offset uses .cv.has-cp instead of :has()");
  const some = (re: RegExp, why: string) => assert.ok(sels.some((x) => re.test(x)), why);
  some(/html\.is-phone/, "phone overscroll is keyed on html.is-phone");
  some(/\.m-app\.has-bar/, "phone bar spacing is keyed on .m-app.has-bar");
  some(/\.cv\.has-cp/, "conversation copy offset is keyed on .cv.has-cp");
});

test("still-list tracks its moves instead of scanning every keyed node for animations", () => {
  // A source rule: a frame's cost is not visible in a render. No loop over the keyed nodes asks each for its animations.
  assert.deepEqual(filesMatching(/for\s*\([^)]*keyed\([^)]*\)\)\s*for\s*\([^)]*getAnimations/), []);
  assert.match(declaration("activeMoves").code, /new Set<Animation>\(\)/, "the running moves are kept in a set");
});

test("upsertThreads batches multiple updates cleanly and respects newer() ordering", () => {
  const s0 = initialStore();
  const t1v1 = mkThread({ id: "h1/t1", rev: 1, title: "one" });
  const t1v2 = mkThread({ id: "h1/t1", rev: 2, title: "one-v2" });
  const t1stale = mkThread({ id: "h1/t1", rev: 1, title: "stale" });
  const t2 = mkThread({ id: "h1/t2", rev: 1, title: "two" });
  const s1 = upsertThreads(s0, [t1v1, t2, t1v2, t1stale]);
  const all = allThreads(s1);
  assert.equal(all["h1/t1"].title, "one-v2");
  assert.equal(all["h1/t2"].title, "two");
  // Applying stale-only updates preserves store identity.
  assert.equal(upsertThreads(s1, [t1stale, { ...t2, rev: 0 }]), s1);
});

// V0.heavy-queue: the host's one queue of heavy jobs, its words on the row, the header and the host's list, and the
// same component on both fronts.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { clockText, entryText, hostQueue, ordinal, threadEntry, waitText, waits, type HeavyEntry } from "../src/heavy-queue.ts";
import type { HostLoad } from "../src/host-load.ts";

const now = Date.parse("2026-12-01T10:00:00Z");
const ago = (s: number) => new Date(now - s * 1000).toISOString();

test("each state has one line: place, job and estimate", () => {
  const cases: [HeavyEntry, string][] = [
    [{ thread: "a", state: "queued", class: "make test", place: 2, since: ago(30), waitSec: 170 }, "Queued 2nd · make test · ~3 min"],
    [{ thread: "a", state: "held", class: "make test", place: 1, since: ago(30) }, "Held: memory short · make test"],
    [{ thread: "a", state: "running", class: "make test", since: ago(80), mem: 2.1e9 }, "Running · make test · 1:20 · 2.1 GB"],
    [{ thread: "a", state: "running", class: "yarn smoke", since: ago(40), late: true }, "Running, admitted late · yarn smoke · 0:40"],
    [{ thread: "a", state: "paused", class: "make test", since: ago(80) }, "Paused: memory · make test"],
    [{ thread: "a", state: "killed", class: "make test", place: 3, since: ago(80) }, "Killed · reruns when memory recovers · make test"],
    [{ thread: "a", state: "turn", class: "go vet", place: 1, since: ago(5), waitSec: 20 }, "Next after memory recovered 1st · go vet · <1 min"],
    [{ thread: "a", state: "unadmitted", command: "cargo build", since: ago(5), mem: 4e9 }, "Not admitted · cargo build · 4.0 GB"],
  ];
  for (const [e, want] of cases) assert.equal(entryText(e, now), want);
});

test("a queued job with no estimate says no time", () => {
  assert.equal(entryText({ thread: "a", state: "queued", class: "make test", place: 1, since: ago(1) }, now), "Queued 1st · make test");
});

test("ordinals, waits and clocks", () => {
  assert.deepEqual([1, 2, 3, 4, 11, 12, 13, 21, 22, 101, 111].map(ordinal), ["1st", "2nd", "3rd", "4th", "11th", "12th", "13th", "21st", "22nd", "101st", "111th"]);
  assert.equal(waitText(59), "<1 min");
  assert.equal(waitText(60), "~1 min");
  assert.equal(waitText(61), "~2 min");
  assert.equal(waitText(3600), "~1 h");
  assert.equal(waitText(4800), "~1 h 20 min");
  assert.equal(clockText(80), "1:20");
  assert.equal(clockText(3723), "1:02:03");
});

test("the waiting states are the ones the owner can act on", () => {
  const st = ["queued", "held", "turn", "killed", "running", "paused", "unadmitted"] as const;
  assert.deepEqual(
    st.filter((s) => waits({ thread: "a", state: s, since: ago(0) })),
    ["queued", "held", "turn", "killed"],
  );
});

const host = (queue?: HeavyEntry[]): HostLoad => ({ host: "host-a", cores: 8, load: [1, 1, 1], cgroups: true, threads: [{ id: "a", memory: 1 }], queue });

test("the host's list puts the waiting jobs first, in their order, then the rest", () => {
  const h = host([
    { thread: "r", state: "running", class: "make test", since: ago(10) },
    { thread: "b", state: "queued", class: "x", place: 2, since: ago(5) },
    { thread: "a", state: "held", class: "y", place: 1, since: ago(9) },
  ]);
  assert.deepEqual(
    hostQueue(h).map((e) => e.thread),
    ["a", "b", "r"],
  );
  assert.equal(threadEntry([host(), h], "b")?.entry.place, 2);
  assert.equal(threadEntry([h], "zzz"), null);
});

const src = (f: string) => readFileSync(new URL(`../src/${f}`, import.meta.url), "utf8");

test("desktop and phone show the same chip, the same list and the same row words", () => {
  assert.match(src("thread.tsx"), /<ThreadHeavyChip t=\{t\} \/>/);
  assert.match(src("phone.tsx"), /<ThreadHeavyChip t=\{t\} phone \/>/);
  const load = src("load-ui.tsx");
  assert.match(load, /<HeavyQueueList h=\{shown\} actions=\{false\}/, "the desktop rail's card lists the queue");
  assert.match(load, /<HeavyQueueList h=\{h\.load\} actions /, "the phone's load sheet lists the queue with its actions");
  assert.match(src("row-ui.tsx"), /<ThreadHeavy e=\{heavy\}/, "the shared row says the job's state");
});

test("the owner's actions are a press: the host command, nothing that opens or focuses by itself", () => {
  const ui = src("heavy-queue-ui.tsx");
  assert.match(ui, /api\.command\(h\.hostId, "host\.heavyQueue", undefined, \{ thread: e\.thread, action \}\)/);
  assert.doesNotMatch(ui, /\.focus\(|autoFocus/);
  const chip = src("thread-load-ui.tsx");
  assert.match(chip, /useState\(false\)/, "the chip's card starts closed");
});

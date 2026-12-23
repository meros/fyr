// V0.thread-load-header: the thread header's CPU and memory meters and the process breakdown a press opens.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeThreadLoad, headerMeters, memText, procRows, procsEmpty, sparkLines, threadRow } from "../src/features/thread/thread-load.ts";
import type { HostLoad } from "../src/features/hosts/host-load.ts";

const host: HostLoad = {
  host: "host-a",
  cores: 16,
  load: [6, 5, 4],
  cgroups: true,
  threads: [
    { id: "t_busy", cpu: 5.4, memory: 6.1e9, peak: 7.8e9 },
    { id: "t_new", memory: 3.8e8 },
  ],
};

test("the meters read the live row; the history's points come first and the live reading is the last point", () => {
  const reply = decodeThreadLoad({ every: 15, history: [{ at: "2026-12-01T10:00:00Z", cpu: 1, memory: 2e9 }, { at: "2026-12-01T10:00:15Z", memory: 3e9 }], peak: 7e9 });
  const m = headerMeters(threadRow([host], "t_busy"), reply)!;
  assert.equal(m.cpu.text, "5.4 cores");
  assert.equal(m.cpu.hot, true);
  assert.deepEqual(m.cpu.spark, [1, undefined, 5.4]);
  assert.equal(m.mem.text, "6.1 GB");
  assert.equal(m.mem.label, "Memory · peak 7.8 GB");
  assert.deepEqual(m.mem.spark, [2e9, 3e9, 6.1e9]);
  assert.equal(m.mem.max, 7.8e9);
});

test("a thread no host reads has no meters; one before its second read shows its memory and no CPU yet", () => {
  assert.equal(headerMeters(threadRow([host], "t_gone"), null), null);
  const m = headerMeters(threadRow([host], "t_new"), null)!;
  assert.equal(m.cpu.text, "…");
  assert.equal(m.cpu.hot, false);
  assert.equal(m.mem.text, "380 MB");
  assert.equal(m.mem.label, "Memory · 10 min");
});

test("the sparkline puts the newest point at the right edge and breaks at a gap", () => {
  const [a, b] = sparkLines([1, 2, undefined, 2], 40, 10, 2, 5);
  assert.equal(a, "10.0,5.0 20.0,1.0");
  // a lone point after a gap draws a short tick ending at the right edge
  assert.equal(b, "39.0,1.0 40.0,1.0");
  assert.equal(sparkLines([], 40, 10, 2).length, 0);
});

test("the breakdown names each command with its count and where it runs, sorted as the host sent it", () => {
  const r = decodeThreadLoad({
    every: 15,
    history: [],
    procs: {
      supported: true,
      procs: [
        { name: "go", command: "go test ./...", group: "job", count: 3, cpu: 4.12, memory: 3.9e9 },
        { name: "claude", command: "claude", group: "cli", count: 1, cpu: 0.3, memory: 5.2e8 },
        { name: "vite", command: "vite", group: "dev.service", count: 1, memory: 2.9e8 },
      ],
    },
  });
  assert.deepEqual(
    procRows(r.procs!).map((x) => [x.name, x.where, x.cpu, x.mem, x.hot]),
    [
      ["go ×3", "heavy job", "4.1", "3.9 GB", true],
      ["claude", "agent", "0.3", "520 MB", false],
      ["vite", "dev", "…", "290 MB", false],
    ],
  );
  assert.equal(procsEmpty(r.procs, false), null);
});

test("without cgroups, before the first read and when the host fails the breakdown says so", () => {
  assert.match(procsEmpty({ supported: false, procs: [] }, false)!, /cannot track processes per thread/);
  assert.match(procsEmpty(undefined, false)!, /Reading/);
  assert.match(procsEmpty(undefined, true)!, /did not answer/);
  assert.match(procsEmpty({ supported: true, procs: [] }, false)!, /No processes/);
  assert.equal(memText(9.9e8), "990 MB");
});

test("a reply with missing lists decodes to empty ones", () => {
  const r = decodeThreadLoad({ history: null, procs: { supported: true, procs: null } });
  assert.deepEqual(r.history, []);
  assert.equal(r.every, 15);
  assert.deepEqual(r.procs, { supported: true, at: undefined, procs: [] });
});

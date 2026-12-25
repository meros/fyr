// Decision 0029 S1 (#185): the ring's colour follows the slowdown and the memory stall level on any host with a
// provider; the tooltip names them; a slot holder's row names its job; Settings lists the measured job classes.
import { test } from "node:test";
import assert from "node:assert/strict";
import { cardLines, jobLines, loadCard, railMeter, threadJob, threadSlot, type HostLoad } from "../src/features/hosts/host-load.ts";

const host: HostLoad = {
  host: "desk",
  cores: 4,
  load: [2, 2, 2],
  cpuPressure: 30,
  cgroups: true,
  agents: { cpu: 1, cpuMax: 4, memory: 4e9, memoryMax: 15e9 },
  threads: [{ id: "t_a", cpu: 2.1, memory: 3.2e9, job: "make test" }, { id: "t_b", cpu: 0.9, memory: 1e9 }],
  slots: { n: 2, held: [{ owner: "t_a", kind: "test" }, { owner: "t_b", kind: "e2e" }], waiting: [] },
  provider: "cgroups",
  capacity: { cpu: 4, memory: 13 * 2 ** 30 },
  slowdown: 1.2,
  headroom: 0.46,
  memoryPressure: 0.4,
  memoryStall: "ok",
  agentsCpuPressure: 35,
};

test("the ring is calm under a 1.5× slowdown, warm from 1.5×, hot from 3× (the load figure stays)", () => {
  assert.equal(railMeter(host).level, "calm");
  assert.equal(railMeter({ ...host, slowdown: 1.5 }).level, "warm");
  assert.equal(railMeter({ ...host, slowdown: 3 }).level, "hot");
  // A high load average alone no longer colours the ring when the host measures its slowdown.
  assert.equal(railMeter({ ...host, load: [9, 9, 9] }).level, "calm");
  assert.equal(railMeter({ ...host, load: [9, 9, 9] }).text, `${Math.round(900 / host.cores)}%`);
});

test("the memory stall level colours the ring too", () => {
  assert.equal(railMeter({ ...host, memoryStall: "elevated" }).level, "warm");
  assert.equal(railMeter({ ...host, memoryStall: "critical" }).level, "hot");
});

test("without a provider (macOS for now) the ring follows the load as before", () => {
  const plain: HostLoad = { host: "mac", cores: 8, load: [9, 1, 1], cgroups: false, threads: [] };
  assert.equal(railMeter(plain).level, "hot");
  assert.equal(railMeter({ ...plain, load: [1, 1, 1] }).level, "calm");
});

test("the tooltip names the slowdown, the memory and the provider", () => {
  const c = loadCard(host);
  const d = cardLines(c);
  assert.equal(d[0], "Calm: New jobs run 1.2× slower than on an idle machine.");
  assert.ok(d.includes("Speed: 1.2× slower than idle · for a new job"), d.join("\n"));
  assert.ok(d.includes("Memory: 46 % free of 14.0 GB · no stalls"), d.join("\n"));
  assert.ok(d.includes("CPU waits: 30 % of the time · agents 35 %"), d.join("\n"));
  assert.equal(c.source, "Measured by cgroups");
  assert.ok(!cardLines(loadCard({ ...host, slowdown: undefined })).some((l) => l.startsWith("Speed")));
  const short = cardLines(loadCard({ ...host, slowdown: 3.1, memoryStall: "critical", memoryPressure: 12 }));
  assert.equal(short[0], "Overloaded: New jobs run 3.1× slower than on an idle machine. Memory is short.");
  assert.ok(short.includes("Memory: 46 % free of 14.0 GB · stalling hard 12.0 %"), short.join("\n"));
});

test("the card says how long the owner's programs wait for the disk (V0.queue-fast-fair)", () => {
  assert.ok(cardLines(loadCard({ ...host, deskDiskPressure: 31.4 })).includes("Disk: your programs wait 31 % of the time"));
  assert.ok(cardLines(loadCard({ ...host, deskDiskPressure: 0.2 })).includes("Disk: free"));
  assert.ok(!cardLines(loadCard(host)).some((l) => l.startsWith("Disk")));
});

test("a holder's row names its job (V0.163: its share without a host's percentages); without a matched command its kind", () => {
  assert.equal(threadSlot([host], "t_a"), "make test");
  assert.equal(threadSlot([host], "t_b"), "e2e job");
  assert.equal(threadJob([host], "t_a"), "make test");
  assert.equal(threadJob([host], "t_b"), null);
  assert.equal(threadJob([{ ...host, slots: { n: 2, held: [], waiting: [] } }], "t_a"), null);
});

test("Settings lists each measured job class in words", () => {
  const h: HostLoad = {
    ...host,
    jobs: [
      { class: "fyr: make test", runs: 12, cores: 2.34, demand: 3.1, peak: 2.1e9, wall: 95, at: "2026-11-17T09:00:00Z" },
      { class: "Acme: yarn screenshot:diff", runs: 1, cores: 1.0, demand: 1.0, peak: 6.5e9, wall: 437, at: "2026-11-17T08:00:00Z" },
    ],
  };
  assert.deepEqual(jobLines(h), [
    { class: "fyr: make test", text: "12 runs · 2.3 cores, would use 3.1 · peak 2.1 GB · 1 min 35 s", cost: "", learned: false },
    { class: "Acme: yarn screenshot:diff", text: "1 run · 1.0 core · peak 6.5 GB · 7 min 17 s", cost: "", learned: false },
  ]);
  assert.deepEqual(jobLines(host), []);
});

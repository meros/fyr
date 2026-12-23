// V0.usage-ledger: the token chip's words, on both fronts.
import { test } from "node:test";
import assert from "node:assert/strict";
import { tokens, usageLabel, usageTitle } from "../src/features/providers/usage.ts";

test("tokens rounds to a short count", () => {
  assert.equal(tokens(undefined), "0");
  assert.equal(tokens(950), "950");
  assert.equal(tokens(1000), "1k");
  assert.equal(tokens(1250), "1.3k");
  assert.equal(tokens(12_345), "12k");
  assert.equal(tokens(1_234_567), "1.2M");
  assert.equal(tokens(25_400_000), "25M");
  assert.equal(tokens(3_000_000_000), "3B");
});

test("no chip before a thread counted anything", () => {
  assert.equal(usageLabel(undefined), "");
  assert.equal(usageLabel({}), "");
  assert.equal(usageLabel({ total: 0 }), "");
  assert.equal(usageTitle(undefined), "");
});

test("the chip says the total and its title each kind", () => {
  const u = { input: 40, output: 5_200, thinking: 800, cacheRead: 1_200_000, cacheWrite1h: 30_000, total: 1_235_240 };
  assert.equal(usageLabel(u), "1.2M tok");
  const t = usageTitle(u);
  assert.match(t, /Input 40 · output 5\.2k \(thinking 800\)/);
  assert.match(t, /Cache read 1\.2M · cache write 30k/);
});

// ---- V0.usage-page ----
import { decodeUsage, mergeUsage, modelLabel, overheadRows, ownCallsFoot, perDay, rangeDays, usageSearch, type HostUsage } from "../src/features/providers/usage.ts";

const desk: HostUsage = {
  hostId: "h1",
  host: "desk",
  groups: [
    { key: { project: "p_1" }, input: 10, output: 5, cacheRead: 100 },
    { key: { project: "p_2" }, input: 1, output: 1, cacheRead: 1 },
    { key: { project: "" }, input: 2 },
  ],
  names: { project: { p_1: { name: "acme/web", link: "l_web" }, p_2: { name: "acme/ops" } } },
};
const lab: HostUsage = {
  hostId: "h2",
  host: "lab",
  groups: [{ key: { project: "p_9" }, input: 20, output: 5, cacheWrite1h: 7 }],
  names: { project: { p_9: { name: "acme/web", link: "l_web" } } },
};

test("a linked project is one row across hosts; others stay their host's", () => {
  const rows = mergeUsage([desk, lab], "project");
  assert.deepEqual(
    rows.map((r) => [r.id, r.label, r.total]),
    [
      ["link:l_web", "acme/web", 147],
      ["h1/p_2", "acme/ops", 3],
      ["h1/", "No project", 2],
    ],
  );
});

test("a provider is its host's, named with the host when there are several", () => {
  const a: HostUsage = { hostId: "h1", host: "desk", groups: [{ key: { provider: "claude" }, input: 1 }], names: { provider: { claude: "Claude" } } };
  const b: HostUsage = { hostId: "h2", host: "lab", groups: [{ key: { provider: "claude" }, input: 2 }], names: { provider: { claude: "Claude" } } };
  const rows = mergeUsage([a, b], "provider");
  assert.equal(rows.length, 2);
  assert.deepEqual(rows.map((r) => r.sub), ["lab", "desk"]);
  assert.equal(mergeUsage([a], "provider")[0].sub, undefined);
});

test("a model is one row everywhere, with a short name", () => {
  const g = (input: number): HostUsage => ({ hostId: "h" + input, host: "x", groups: [{ key: { model: "claude-opus-5-5" }, input }], names: {} });
  const rows = mergeUsage([g(1), g(2)], "model");
  assert.equal(rows.length, 1);
  assert.equal(rows[0].label, "Opus 5.5");
  assert.equal(rows[0].input, 3);
  assert.equal(modelLabel("gpt-x"), "gpt-x");
  assert.equal(modelLabel(""), "Unknown");
});

test("Fyr's own calls are every source but turns", () => {
  const h: HostUsage = { hostId: "h", host: "x", groups: [{ key: { source: "turn" }, input: 9 }, { key: { source: "job:title" }, input: 1 }], names: {} };
  assert.deepEqual(overheadRows([h]).map((r) => r.label), ["Titles"]);
});

test("rangeDays ends today and perDay fills the empty days", () => {
  const now = new Date(2026, 10, 23, 1, 0).getTime();
  assert.deepEqual(rangeDays("today", now), ["2026-11-23"]);
  const week = rangeDays("7d", now);
  assert.equal(week.length, 7);
  assert.equal(week[0], "2026-11-17");
  const h: HostUsage = { hostId: "h", host: "x", groups: [{ key: { day: "2026-11-20" }, output: 4 }], names: {} };
  assert.deepEqual(perDay([h], week).filter((d) => d.total).map((d) => [d.day, d.total]), [["2026-11-20", 4]]);
});

test("the query string and a host's answer read defensively", () => {
  assert.equal(usageSearch({ group: ["model", "part"], from: "2026-11-01", where: { project: "p_1" } }), "?group=model%2Cpart&from=2026-11-01&project=p_1");
  assert.equal(usageSearch({ group: [] }), "");
  const d = decodeUsage({ groups: [{ input: 1 }] }, "h", "x");
  assert.deepEqual(d.groups[0].key, {});
  assert.deepEqual(decodeUsage(null, "h", "x").groups, []);
});

import { todayHours, todayRange } from "../src/features/providers/usage.ts";

test("today's hours run from local midnight to the hour now, from the hosts' UTC hours", () => {
  const now = new Date(2026, 10, 23, 14, 32).getTime();
  const utcHour = (h: number) => new Date(2026, 10, 23, h, 0).toISOString().slice(0, 13);
  const yesterday = new Date(2026, 10, 22, 23, 0).toISOString().slice(0, 13);
  const h: HostUsage = { hostId: "h", host: "x", groups: [{ key: { hour: utcHour(9) }, output: 5 }, { key: { hour: utcHour(14) }, input: 2 }, { key: { hour: yesterday }, input: 99 }], names: {} };
  const hrs = todayHours([h], now);
  assert.equal(hrs.length, 15);
  assert.equal(hrs[0].at, "00:00");
  assert.equal(hrs[9].total, 5);
  assert.deepEqual([hrs[14].total, hrs[14].now], [2, true]);
  assert.equal(hrs.reduce((n, x) => n + x.total, 0), 7); // yesterday's hour is left out
  assert.deepEqual(todayRange(now), { from: "2026-11-22", to: "2026-11-23" });
});

import { decodeOverhead, mergeOverhead, overheadKinds } from "../src/features/providers/usage.ts";

test("V0.usage-overhead: the hosts' overhead adds up by part, and says what waits for calibration", () => {
  const a = decodeOverhead({ parts: { static: { cacheRead: 100, cacheWrite: 10 }, forced: { output: 5 } }, uncalibrated: 3 }, "h1", "desk");
  const b = decodeOverhead({ parts: { static: { cacheRead: 50 }, resident: { cacheRead: 7 } } }, "h2", "lab");
  const { lines, uncalibrated } = mergeOverhead([a, b]);
  assert.deepEqual(lines.map((l) => [l.id, l.total]), [["static", 160], ["resident", 7], ["forced", 5]]);
  assert.equal(uncalibrated, 3);
  assert.equal(overheadKinds(lines[0]), "cache read 150 · cache write 10");
  assert.equal(overheadKinds({ ...lines[0], kinds: {} }), "none");
  assert.deepEqual(decodeOverhead(null, "h", "x"), { hostId: "h", host: "x", parts: {}, uncalibrated: 0 });
});

test("V0.usage-no-turns-note: a range of Fyr's own calls only says it has no agent turns", () => {
  assert.match(ownCallsFoot(268, 268), /100 % of the range's tokens\. No agent turns in this range\.$/);
  assert.match(ownCallsFoot(268, 536), /50 % of the range's tokens\.$/);
  assert.doesNotMatch(ownCallsFoot(0, 0), /No agent turns/);
});

// ---- V0.usage-quota ----
import {
  buildQuotaCalib,
  cacheHitRate,
  decodeUsageQuota,
  estimateQuotaShare,
  formatQuotaPct,
  formatQuotaTag,
  modelWeight,
  primaryQuotaEst,
  weightedTokens,
  type HostUsageQuota,
} from "../src/features/providers/usage.ts";

test("V0.usage-quota: weightedTokens, modelWeight and cacheHitRate", () => {
  assert.equal(modelWeight("claude-opus-5-5"), 1.67);
  assert.equal(modelWeight("claude-haiku-5-5"), 0.33);
  assert.equal(modelWeight("gemini-3-flash"), 0.33);
  assert.equal(modelWeight("claude-sonnet-5-5"), 1);
  assert.equal(weightedTokens({ input: 100, output: 20, cacheRead: 1000, cacheWrite5m: 40, cacheWrite1h: 50 }), 100 + 100 + 100 + 50 + 100);
  assert.equal(Math.round((cacheHitRate({ input: 10, cacheRead: 90 }) ?? 0) * 10) / 10, 90);
  assert.equal(cacheHitRate({ output: 50 }), null);
});

test("V0.usage-quota: calibration prefers unscoped windows and estimates single vs pooled accounts", () => {
  const h1: HostUsageQuota = decodeUsageQuota(
    {
      accounts: [
        {
          account: "a_1",
          label: "Claude",
          kind: "anthropic-oauth",
          windows: [
            { name: "5 h", spanHours: 5, usedPct: 30, weightedPerPct: 10_000 },
            { name: "7 d", spanHours: 168, usedPct: 50, weightedPerPct: 100_000 },
            { name: "7 d Opus", spanHours: 168, scope: "Opus", usedPct: 40, weightedPerPct: 80_000 },
          ],
        },
      ],
    },
    "h1",
    "desk",
  );
  const h2: HostUsageQuota = decodeUsageQuota(
    {
      accounts: [
        {
          account: "a_2",
          label: "Claude",
          kind: "anthropic-oauth",
          windows: [
            { name: "5 h", spanHours: 5, usedPct: 10, weightedPerPct: 10_000 },
            { name: "7 d", spanHours: 168, usedPct: 20, weightedPerPct: 100_000 },
          ],
        },
      ],
    },
    "h2",
    "lab",
  );
  const calib = buildQuotaCalib([h1, h2]);
  // Single account: exact w / wPerPct
  const single = estimateQuotaShare({ "h1/a_1": 250_000 }, calib);
  assert.deepEqual(single.short, { name: "5 h", pct: 25, pooled: false });
  assert.deepEqual(single.long, { name: "7 d", pct: 2.5, pooled: false });
  // Two accounts: pooled capacity (600k + 200k) / (100k + 100k) = 4 % of combined 7 d
  const pooled = estimateQuotaShare({ "h1/a_1": 600_000, "h2/a_2": 200_000 }, calib);
  assert.deepEqual(pooled.long, { name: "7 d", pct: 4, pooled: true });
  assert.equal(primaryQuotaEst(single, "today")?.name, "5 h");
  assert.equal(primaryQuotaEst(single, "7d")?.name, "7 d");
  assert.deepEqual(decodeUsageQuota(null, "h", "x"), { hostId: "h", host: "x", accounts: [] });
});

test("V0.usage-quota: formatQuotaPct and formatQuotaTag stay readable from tiny to multi-window", () => {
  assert.equal(formatQuotaPct(0), "0%");
  assert.equal(formatQuotaPct(0.02), "<0.1%");
  assert.equal(formatQuotaPct(1.44), "1.4%");
  assert.equal(formatQuotaPct(61.4), "61%");
  assert.equal(formatQuotaPct(240), "2.4×");
  assert.equal(formatQuotaTag({ name: "7 d", pct: 61 }), "~61% of 7 d");
  assert.equal(formatQuotaTag({ name: "7 d", pct: 240 }), "~2.4× 7 d");
});

test("V0.usage-quota: mergeUsage tracks per-account weighted totals when account is in the rollup", () => {
  const h: HostUsage = {
    hostId: "h1",
    host: "desk",
    groups: [
      { key: { model: "claude-opus-5-5", account: "a_1" }, input: 100, output: 10, weighted: 250 },
      { key: { model: "claude-opus-5-5", account: "a_2" }, input: 50, output: 5, weighted: 125 },
    ],
    names: {},
  };
  const rows = mergeUsage([h], "model");
  assert.equal(rows.length, 1);
  assert.equal(rows[0].weighted, 375);
  assert.deepEqual(rows[0].byAccount, { "h1/a_1": 250, "h1/a_2": 125 });
});

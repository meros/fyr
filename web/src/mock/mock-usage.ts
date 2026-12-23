// V0.usage-page: a mock usage ledger, rolled up as a host would answer GET /api/usage. Deterministic: the same days,
// threads and models every run, so the layout test sees the same page.
import { localDay, weightedTokens, type HostUsage, type HostUsageQuota, type QuotaWindowEst, type UsageGroup, type UsageQuery } from "../features/providers/usage.ts";

interface Rec {
  daysAgo: number;
  /** the local hour of day it happened in */
  hourOfDay?: number;
  source: string;
  trigger: string;
  thread: string;
  project: string;
  provider: string;
  account: string;
  billing: string;
  model: string;
  part: string;
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite1h: number;
}

function ledger(lab: boolean): Rec[] {
  const out: Rec[] = [];
  const threads = lab ? ["t_lab1"] : ["t_mapperf", "t_lasso", "t_w3", "t_s4"];
  for (let d = 0; d < 40; d++) {
    threads.forEach((thread, i) => {
      if ((d + i) % 3 === 2) return; // not every thread every day
      const k = 1 + ((d * 7 + i * 3) % 5);
      const base = { daysAgo: d, hourOfDay: (8 + d * 5 + i * 3) % 14, thread, project: thread === "t_s4" ? "" : lab ? "p_lab" : "p_web", provider: "claude", account: lab ? "a_lab" : "a_desk", billing: "subscription" };
      out.push({ ...base, source: "turn", trigger: i % 2 ? "notice" : "owner", model: "claude-opus-5-5", part: "main", input: 40 * k, output: 6_000 * k, cacheRead: 900_000 * k, cacheWrite1h: 40_000 * k });
      out.push({ ...base, source: "turn", trigger: i % 2 ? "notice" : "owner", model: "claude-haiku-5-5", part: "other", input: 3_000 * k, output: 90 * k, cacheRead: 0, cacheWrite1h: 0 });
      if (i === 0) out.push({ ...base, source: "turn", trigger: "background", model: "claude-opus-5-5", part: "other", input: 20 * k, output: 9_000 * k, cacheRead: 1_200_000 * k, cacheWrite1h: 60_000 * k });
      out.push({ ...base, source: "job:title", trigger: "", model: "claude-haiku-5-5", part: "main", input: 2_500, output: 12, cacheRead: 0, cacheWrite1h: 0 });
    });
    if (!lab) out.push({ daysAgo: d, source: "job:approval", trigger: "", thread: "t_mapperf", project: "p_web", provider: "claude", account: "a_desk", billing: "subscription", model: "claude-haiku-5-5", part: "main", input: 4_000, output: 60, cacheRead: 0, cacheWrite1h: 0 });
  }
  return out;
}

const NAMES = {
  thread: { t_mapperf: "Map perf", t_lasso: "Lasso polygon perf", t_w3: "Listing cards v2", t_s4: "Pick a dishwasher under 8 000 kr", t_lab1: "Train the ranker" },
  project: { p_web: { name: "acme/web", link: "l_web" }, p_lab: { name: "acme/web", link: "l_web" } },
  provider: { claude: "Claude" },
  account: { a_desk: "Claude", a_lab: "Claude" },
};

/** One host's answer to the query; lab is the second host of a two-host mock. */
export function mockUsage(q: UsageQuery, now: number, hostId: string, host: string, lab = false): HostUsage {
  const at = (ago: number, h: number) => {
    const d = new Date(now);
    d.setHours(h, 0, 0, 0);
    d.setDate(d.getDate() - ago);
    return d;
  };
  // Today's records spread over the hours so far (8:00 to now), as a working day; the UTC hour is what a host files.
  const nowH = new Date(now).getHours();
  const rows = ledger(lab)
    .map((r) => {
      const h = r.daysAgo === 0 ? (r.hourOfDay ?? 9) % (nowH + 1) : Math.min((r.hourOfDay ?? 9) + 8, 23);
      const t = at(r.daysAgo, h);
      return { ...r, day: localDay(t), hour: t.toISOString().slice(0, 13) };
    })
    .filter((r) => (!q.from || r.day >= q.from) && (!q.to || r.day <= q.to))
    .filter((r) => Object.entries(q.where ?? {}).every(([k, v]) => String((r as Record<string, unknown>)[k] ?? "") === v));
  const groups = new Map<string, UsageGroup>();
  for (const r of rows) {
    const key: Record<string, string> = {};
    for (const k of q.group) key[k] = String((r as Record<string, unknown>)[k] ?? "");
    const id = JSON.stringify(key);
    const g = groups.get(id) ?? { key, reports: 0, weighted: 0, input: 0, output: 0, cacheRead: 0, cacheWrite5m: 0, cacheWrite1h: 0, thinking: 0 };
    g.reports! += 1;
    g.input! += r.input;
    g.output! += r.output;
    g.cacheRead! += r.cacheRead;
    g.cacheWrite1h! += r.cacheWrite1h;
    g.weighted! += weightedTokens({ input: r.input, output: r.output, cacheRead: r.cacheRead, cacheWrite1h: r.cacheWrite1h }, r.model);
    groups.set(id, g);
  }
  return { hostId, host, groups: [...groups.values()], names: NAMES };
}

/** V0.usage-quota: deterministic mock quota calibration consistent with mockUsage's ledger. */
export function mockUsageQuota(now: number, hostId: string, host: string, lab = false): HostUsageQuota {
  const from7d = localDay(new Date(now - 6 * 86_400_000));
  const toNow = localDay(new Date(now));
  const u7 = mockUsage({ from: from7d, to: toNow, group: [] }, now, hostId, host, lab).groups[0];
  const raw7 = (u7?.input ?? 0) + (u7?.output ?? 0) + (u7?.cacheRead ?? 0) + (u7?.cacheWrite1h ?? 0);
  const w7 = u7?.weighted ?? 1;
  const rep7 = u7?.reports ?? 0;
  const iso = (minOffset: number) => new Date(now + minOffset * 60_000).toISOString();

  const makeWin = (name: string, spanHours: number, usedPct: number, resetsInMin: number, winRaw: number, winW: number, winRep: number, method: string, samples: number, scope?: string): QuotaWindowEst => {
    const spanMin = spanHours * 60;
    const elapsedPct = Math.round(Math.max(0, Math.min(100, ((spanMin - resetsInMin) / spanMin) * 100)) * 10) / 10;
    const projectedPct = elapsedPct >= 5 ? Math.round((usedPct / (elapsedPct / 100)) * 10) / 10 : undefined;
    const runOutAt =
      projectedPct && projectedPct > 100 && usedPct < 100
        ? new Date(now - (spanMin - resetsInMin) * 60_000 + ((spanMin - resetsInMin) * 60_000 * 100) / usedPct).toISOString()
        : undefined;
    const wPerPct = Math.round(winW / Math.max(1, usedPct));
    const rawPerPct = Math.round(winRaw / Math.max(1, usedPct));
    return {
      name,
      spanHours,
      ...(scope ? { scope } : {}),
      usedPct,
      resetsAt: iso(resetsInMin),
      elapsedPct,
      projectedPct,
      ...(runOutAt ? { runOutAt } : {}),
      windowTokens: winRaw,
      windowWeighted: Math.round(winW),
      windowReports: winRep,
      windowObservedPct: usedPct,
      weightedPerPct: wPerPct,
      estTokensPerPct: rawPerPct,
      estWindowTokens: rawPerPct * 100,
      estRemainingTokens: Math.round(rawPerPct * Math.max(0, 100 - usedPct)),
      method,
      samples,
    };
  };

  if (lab) {
    const raw5 = Math.round(raw7 * 0.14);
    const w5 = w7 * 0.14;
    return {
      hostId,
      host,
      accounts: [
        {
          account: "a_lab",
          label: "Claude",
          providers: ["claude"],
          kind: "anthropic-oauth",
          updatedAt: iso(-3),
          windows: [
            makeWin("5 h", 5, 12, 200, raw5, w5, Math.max(1, Math.round(rep7 * 0.14)), "samples", 4),
            makeWin("7 d", 168, 23, 4 * 1440, raw7, w7, rep7, "samples", 8),
          ],
        },
      ],
    };
  }
  const raw5 = Math.round(raw7 * 0.11);
  const w5 = w7 * 0.11;
  return {
    hostId,
    host,
    accounts: [
      {
        account: "a_desk",
        label: "Claude",
        providers: ["claude"],
        kind: "anthropic-oauth",
        updatedAt: iso(-2),
        windows: [
          makeWin("5 h", 5, 34, 130, raw5, w5, Math.max(1, Math.round(rep7 * 0.12)), "samples", 6),
          makeWin("7 d", 168, 61, 66 * 60, raw7, w7, rep7, "samples", 14),
        ],
      },
      {
        account: "a_desk_ds",
        label: "DeepSeek",
        providers: ["claudeDeepseek"],
        kind: "deepseek",
        updatedAt: iso(-4),
        balance: { amount: 18.4, currency: "USD" },
      },
    ],
  };
}

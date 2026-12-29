/** V0.usage-ledger (decision 0041): a thread's tokens, as both fronts show them. Tokens only: no money, since a
 *  subscription is not billed per token. The total is a plain sum of the kinds, a count and not a weight; the title
 *  says each kind. */

import type { HostId } from "../../state/hostid.ts";
import { accountOf, type LinkedAccount } from "./linked.ts";

/** A sum of tokens by kind, as the host sends it (api.Usage). Thinking is part of output. */
export interface Usage {
  input?: number;
  output?: number;
  cacheRead?: number;
  cacheWrite5m?: number;
  cacheWrite1h?: number;
  thinking?: number;
  total?: number;
}

/** 950 → "950", 12_345 → "12k", 1_234_567 → "1.2M", 25_000_000 → "25M". */
export function tokens(n: number | undefined): string {
  const v = Math.max(0, Math.round(n ?? 0));
  if (v < 1000) return String(v);
  if (v < 1_000_000) return `${v < 10_000 ? (v / 1000).toFixed(1).replace(/\.0$/, "") : Math.round(v / 1000)}k`;
  if (v < 1_000_000_000) return `${v < 10_000_000 ? (v / 1e6).toFixed(1).replace(/\.0$/, "") : Math.round(v / 1e6)}M`;
  return `${(v / 1e9).toFixed(1).replace(/\.0$/, "")}B`;
}

/** The chip's words, or "" when the thread has counted nothing. */
export function usageLabel(u: Usage | undefined): string {
  if (!u || !u.total) return "";
  return `${tokens(u.total)} tok`;
}

/** The chip's title: each kind on its own line. */
export function usageTitle(u: Usage | undefined): string {
  if (!u || !u.total) return "";
  const lines = [
    `Tokens this thread used: ${tokens(u.total)}`,
    `Input ${tokens(u.input)} · output ${tokens(u.output)}${u.thinking ? ` (thinking ${tokens(u.thinking)})` : ""}`,
    `Cache read ${tokens(u.cacheRead)} · cache write ${tokens((u.cacheWrite5m ?? 0) + (u.cacheWrite1h ?? 0))}`,
    "A plain sum of the kinds, with subagents and the CLI's own calls",
  ];
  return lines.join("\n");
}

// ---- V0.usage-page: the Usage page in Settings, on both fronts ----

/** One rollup row of a host: its key values by API name, and its sums. The host sends no total (store.UsageGroup):
 *  mergeUsage adds it. */
export interface UsageGroup extends Omit<Usage, "total"> {
  key: Record<string, string>;
  reports?: number;
  weighted?: number;
  webSearch?: number;
  webFetch?: number;
}

export interface UsageNames {
  thread?: Record<string, string>;
  project?: Record<string, { name: string; link?: string }>;
  provider?: Record<string, string>;
  account?: Record<string, string>;
}

/** A host's answer to GET /api/usage, stamped with the host it came from. */
export interface HostUsage {
  hostId: string;
  host: string;
  groups: UsageGroup[];
  names: UsageNames;
}

export interface UsageQuery {
  from?: string;
  to?: string;
  group: string[];
  where?: Record<string, string>;
}

/** The query string of a rollup: group, from, to, then the filters. */
export function usageSearch(q: UsageQuery): string {
  const s = new URLSearchParams();
  if (q.group.length) s.set("group", q.group.join(","));
  if (q.from) s.set("from", q.from);
  if (q.to) s.set("to", q.to);
  for (const [k, v] of Object.entries(q.where ?? {})) s.set(k, v);
  const t = s.toString();
  return t ? `?${t}` : "";
}

export type UsageRange = "today" | "7d" | "30d" | "90d";
export const RANGES: { value: UsageRange; label: string }[] = [
  { value: "today", label: "Today" },
  { value: "7d", label: "7 days" },
  { value: "30d", label: "30 days" },
  { value: "90d", label: "90 days" },
];

/** A local day, YYYY-MM-DD (each host files its rows under its own local day). */
export function localDay(d: Date): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/** The days a range covers, oldest first, ending today. */
export function rangeDays(r: UsageRange, now: number): string[] {
  const n = r === "today" ? 1 : r === "7d" ? 7 : r === "30d" ? 30 : 90;
  const out: string[] = [];
  const d = new Date(now);
  d.setHours(12, 0, 0, 0); // a daylight-saving change never skips or repeats a day
  for (let i = n - 1; i >= 0; i--) {
    const x = new Date(d);
    x.setDate(d.getDate() - i);
    out.push(localDay(x));
  }
  return out;
}

export type UsageBy = "model" | "account" | "provider" | "project" | "thread" | "source" | "trigger" | "part" | "billing" | "host";
export const BYS: { value: UsageBy; label: string }[] = [
  { value: "model", label: "Model" },
  { value: "account", label: "Account" },
  { value: "provider", label: "Provider" },
  { value: "project", label: "Project" },
  { value: "thread", label: "Thread" },
  { value: "source", label: "Source" },
  { value: "trigger", label: "Started by" },
  { value: "part", label: "Agent" },
  { value: "billing", label: "Billing" },
  { value: "host", label: "Host" },
];

const SOURCES: Record<string, string> = {
  turn: "Agent turns",
  "job:title": "Titles",
  "job:search": "Search",
  "job:question": "Question check",
  "job:approval": "Approval judge",
  "job:setup": "Project setup",
  calibration: "Overhead calibration",
};
const TRIGGERS: Record<string, string> = {
  owner: "Your message",
  thread: "Another thread",
  view: "Live view",
  handover: "Handover",
  notice: "Fyr notice",
  wake: "Wake-up",
  background: "Agent on its own",
  "": "Not a turn",
};
const PARTS: Record<string, string> = { main: "Main agent", other: "Subagents and CLI calls" };
const BILLING: Record<string, string> = { subscription: "Subscription", "api-key": "API key", endpoint: "Other endpoint", none: "None", "": "Unknown" };

/** A merged row: one entity across hosts. */
export interface UsageRow extends Required<Pick<Usage, "input" | "output" | "cacheRead" | "cacheWrite5m" | "cacheWrite1h" | "thinking">> {
  id: string;
  label: string;
  /** a second line: the host, for a thing that lives on one */
  sub?: string;
  total: number;
  weighted: number;
  reports: number;
  /** each host's own value of the key for this row (a linked project has one per host) */
  hosts: Record<string, string>;
  /** quota-weighted units contributed by each (hostId/account) pair when account was in the rollup */
  byAccount: Record<string, number>;
}

/** What the page is narrowed to: a key, its label, and each host's value. A model, a source, a trigger, a part or a
 *  billing is the same on every host (global); a project, a provider, an account or a host is asked of its hosts only. */
export interface UsageFilter {
  key: UsageBy;
  label: string;
  hosts: Record<string, string>;
  global: boolean;
}

const GLOBAL: ReadonlySet<string> = new Set(["model", "source", "trigger", "part", "billing"]);

/** The filter a tap on a row sets; a thread row opens its thread instead, so it has none. */
export function filterOf(by: UsageBy, r: UsageRow): UsageFilter | null {
  if (by === "thread") return null;
  return { key: by, label: r.label, hosts: r.hosts, global: GLOBAL.has(by) };
}

/** Each host's filter, or undefined to ask every host: a global key asks all of them for its one value, a host's key
 *  only the hosts that have it. */
export function perHostWhere(f: UsageFilter | null): Record<string, Record<string, string>> | undefined {
  if (!f || f.global) return undefined;
  const out: Record<string, Record<string, string>> = {};
  for (const [h, v] of Object.entries(f.hosts)) out[h] = f.key === "host" ? {} : { [f.key]: v };
  return out;
}

/** The filter every host gets: a global key's one value. */
export function globalWhere(f: UsageFilter | null): Record<string, string> | undefined {
  if (!f || !f.global) return undefined;
  const v = Object.values(f.hosts)[0];
  return v === undefined ? undefined : { [f.key]: v };
}

/** "claude-sonnet-5-5" → "Sonnet 5.5"; other names are kept. */
export function modelLabel(m: string): string {
  const x = /^claude-([a-z]+)-(\d+)-(\d+)/.exec(m);
  if (!x) return m || "Unknown";
  return `${x[1][0].toUpperCase()}${x[1].slice(1)} ${x[2]}.${x[3]}`;
}

/** Joins the hosts' answers into one list by the group key, biggest first. A thread, a provider and an account belong
 *  to their host; a linked project, provider or account is one row across hosts; a model, a day, a source or a trigger
 *  is one row everywhere. */
export function mergeUsage(hosts: HostUsage[], by: UsageBy | "day" | "hour", linkOf?: LinkOf): UsageRow[] {
  const many = hosts.length > 1;
  const rows = new Map<string, UsageRow>();
  for (const h of hosts) {
    for (const g of h.groups) {
      const v = by === "host" ? h.host : (g.key[by] ?? "");
      let id = v;
      let label = v;
      let sub: string | undefined;
      switch (by) {
        case "host":
          id = h.hostId;
          break;
        case "model":
          label = modelLabel(v);
          break;
        case "source":
          label = SOURCES[v] ?? v;
          break;
        case "trigger":
          label = TRIGGERS[v] ?? v;
          break;
        case "part":
          label = PARTS[v] ?? v;
          break;
        case "billing":
          label = BILLING[v] ?? v;
          break;
        case "project": {
          const p = h.names.project?.[v];
          id = p?.link ? `link:${p.link}` : `${h.hostId}/${v}`;
          label = v ? (p?.name ?? v) : "No project";
          break;
        }
        case "thread":
          id = `${h.hostId}/${v}`;
          label = v ? (h.names.thread?.[v] || "Thread no longer here") : "No thread";
          sub = many ? h.host : undefined;
          break;
        case "provider":
          id = `${h.hostId}/${v}`;
          label = h.names.provider?.[v] ?? (v || "Unknown");
          sub = many ? h.host : undefined;
          break;
        case "account":
          id = `${h.hostId}/${v}`;
          label = h.names.account?.[v] ?? (v ? "A removed provider" : "Unknown");
          sub = many ? h.host : undefined;
          break;
      }
      if (by === "provider" || by === "account") {
        const link = linkOf?.(h.hostId, by, v);
        if (link) id = `link:${link}`;
      }
      const r = rows.get(id) ?? { id, label, sub, hosts: {}, byAccount: {}, input: 0, output: 0, cacheRead: 0, cacheWrite5m: 0, cacheWrite1h: 0, thinking: 0, total: 0, weighted: 0, reports: 0 };
      if (r.sub && sub && !(h.hostId in r.hosts)) r.sub = r.sub === sub ? sub : `${r.sub}, ${sub}`;
      r.hosts[h.hostId] = v;
      r.input += g.input ?? 0;
      r.output += g.output ?? 0;
      r.cacheRead += g.cacheRead ?? 0;
      r.cacheWrite5m += g.cacheWrite5m ?? 0;
      r.cacheWrite1h += g.cacheWrite1h ?? 0;
      r.thinking += g.thinking ?? 0;
      r.reports += g.reports ?? 0;
      const w = g.weighted ?? weightedTokens(g, g.key.model);
      r.weighted += w;
      const acct = g.key.account;
      if (acct !== undefined) {
        const ak = `${h.hostId}/${acct}`;
        r.byAccount[ak] = (r.byAccount[ak] ?? 0) + w;
      }
      r.total = r.input + r.output + r.cacheRead + r.cacheWrite5m + r.cacheWrite1h;
      rows.set(id, r);
    }
  }
  return [...rows.values()].sort((a, b) => b.total - a.total || a.label.localeCompare(b.label));
}

/** The tokens of each day of the range, zero for a day with none. Carries weighted tokens, reports and per-account
 *  shares so the daily chart can also show estimated quota % and hover/tap breakdowns. */
export function perDay(hosts: HostUsage[], days: string[]): { day: string; total: number; weighted: number; reports: number; input: number; output: number; cacheRead: number; cacheWrite: number; byAccount: Record<string, number> }[] {
  const by = new Map(mergeUsage(hosts, "day").map((r) => [r.id, r]));
  return days.map((day) => {
    const r = by.get(day);
    return {
      day,
      total: r?.total ?? 0,
      weighted: r?.weighted ?? 0,
      reports: r?.reports ?? 0,
      input: r?.input ?? 0,
      output: r?.output ?? 0,
      cacheRead: r?.cacheRead ?? 0,
      cacheWrite: (r?.cacheWrite5m ?? 0) + (r?.cacheWrite1h ?? 0),
      byAccount: r?.byAccount ?? {},
    };
  });
}

/** Fyr's own calls: every source that is not an agent's turn. */
export function overheadRows(hosts: HostUsage[]): UsageRow[] {
  return mergeUsage(hosts, "source").filter((r) => r.id !== "turn");
}

/** A host's answer, read defensively: a missing list or map is empty. */
export function decodeUsage(raw: unknown, hostId: string, host: string): HostUsage {
  const j = (raw && typeof raw === "object" ? raw : {}) as { groups?: unknown; names?: unknown };
  const groups = Array.isArray(j.groups) ? (j.groups as UsageGroup[]).map((g) => ({ ...g, key: g && typeof g.key === "object" && g.key ? g.key : {} })) : [];
  const names = (j.names && typeof j.names === "object" ? j.names : {}) as UsageNames;
  return { hostId, host, groups, names };
}

/** V0.usage-page: today's tokens by local hour, midnight to the hour now, from the hosts' UTC hours ("2026-11-23T17").
 *  A UTC hour goes to the local hour it starts in (a zone with a half-hour offset gives each to one local hour). Hours
 *  after now are left out. */
export function todayHours(hosts: HostUsage[], now: number): { at: string; total: number; weighted: number; reports: number; input: number; output: number; cacheRead: number; cacheWrite: number; byAccount: Record<string, number>; now: boolean }[] {
  const start = new Date(now);
  start.setHours(0, 0, 0, 0);
  const cur = new Date(now).getHours();
  const out = Array.from({ length: cur + 1 }, (_, h) => ({
    at: `${String(h).padStart(2, "0")}:00`,
    total: 0,
    weighted: 0,
    reports: 0,
    input: 0,
    output: 0,
    cacheRead: 0,
    cacheWrite: 0,
    byAccount: {} as Record<string, number>,
    now: h === cur,
  }));
  for (const r of mergeUsage(hosts, "hour")) {
    const t = Date.parse(`${r.id}:00:00Z`);
    if (!Number.isFinite(t) || t < start.getTime() || t > now) continue;
    const h = new Date(t).getHours();
    const b = out[h];
    if (!b) continue;
    b.total += r.total;
    b.weighted += r.weighted;
    b.reports += r.reports;
    b.input += r.input;
    b.output += r.output;
    b.cacheRead += r.cacheRead;
    b.cacheWrite += r.cacheWrite5m + r.cacheWrite1h;
    for (const [k, v] of Object.entries(r.byAccount)) b.byAccount[k] = (b.byAccount[k] ?? 0) + v;
  }
  return out;
}

/** The days to ask for today's hours: yesterday and today, so a UTC hour that is today here is in the range. */
export function todayRange(now: number): { from: string; to: string } {
  const d = new Date(now);
  d.setHours(12, 0, 0, 0);
  const y = new Date(d);
  y.setDate(d.getDate() - 1);
  return { from: localDay(y), to: localDay(d) };
}

// ---- V0.usage-overhead: Fyr's overhead inside agent turns ----

/** A host's answer to GET /api/usage/overhead: tokens by part (static, resident, forced) and kind. */
export interface HostOverhead {
  hostId: string;
  host: string;
  parts: Record<string, Record<string, number>>;
  uncalibrated: number;
}

export function decodeOverhead(raw: unknown, hostId: string, host: string): HostOverhead {
  const j = (raw && typeof raw === "object" ? raw : {}) as { parts?: unknown; uncalibrated?: unknown };
  const parts = (j.parts && typeof j.parts === "object" ? j.parts : {}) as Record<string, Record<string, number>>;
  return { hostId, host, parts, uncalibrated: typeof j.uncalibrated === "number" ? j.uncalibrated : 0 };
}

/** One overhead line of the page. */
export interface OverheadLine {
  id: "static" | "resident" | "forced";
  label: string;
  desc: string;
  total: number;
  kinds: Record<string, number>;
}

const OVERHEAD: { id: OverheadLine["id"]; label: string; desc: string }[] = [
  { id: "static", label: "Fixed context", desc: "Fyr's prompt and tools, in every request: measured once per build and model" },
  { id: "resident", label: "Tool results and notices", desc: "Fyr's tool calls, their results and its notices, read again by each later request: estimated" },
  { id: "forced", label: "Forced view turns", desc: "Requests the Stop hook forced to keep the live view: input exact, output a lower bound" },
];

/** The hosts' overhead added by part; uncalibrated is the requests whose fixed context is not measured yet. */
export function mergeOverhead(hosts: HostOverhead[]): { lines: OverheadLine[]; uncalibrated: number } {
  const lines = OVERHEAD.map((o) => ({ ...o, total: 0, kinds: {} as Record<string, number> }));
  let uncalibrated = 0;
  for (const h of hosts) {
    uncalibrated += h.uncalibrated;
    for (const l of lines) {
      for (const [k, n] of Object.entries(h.parts[l.id] ?? {})) {
        if (typeof n !== "number") continue;
        l.kinds[k] = (l.kinds[k] ?? 0) + n;
        l.total += n;
      }
    }
  }
  return { lines, uncalibrated };
}

const KIND_WORDS: Record<string, string> = { input: "input", output: "output", cacheRead: "cache read", cacheWrite: "cache write" };

/** "cache read 1.2M · cache write 30k" */
export function overheadKinds(l: OverheadLine): string {
  const parts = Object.entries(l.kinds)
    .filter(([, n]) => n > 0)
    .map(([k, n]) => `${KIND_WORDS[k] ?? k} ${tokens(n)}`);
  return parts.join(" · ") || "none";
}

/** V0.usage-no-turns-note: the footer of Fyr's own calls, with their share of the range; when the range holds no agent
 *  turn (they are all of it) it says so, so that 100 % does not read as a fault. */
export function ownCallsFoot(own: number, total: number): string {
  const share = total ? Math.round((own / total) * 1000) / 10 : 0;
  const base = `Titles, search, the question check, the approval judge and project setup: ${share} % of the range's tokens.`;
  return own > 0 && own >= total ? `${base} No agent turns in this range.` : base;
}

// ---- V0.usage-quota: quota calibration, pacing and estimated quota share ----

/** Relative quota-cost weight by model tier, matching internal/usage.ModelWeight and store.weightedSQL. */
export function modelWeight(model?: string): number {
  const low = (model ?? "").toLowerCase();
  if (low.includes("opus")) return 1.67;
  if (low.includes("haiku") || low.includes("flash") || low.includes("mini")) return 0.33;
  return 1;
}

/** Input-equivalent quota-weighted token units: input 1×, output 5×, cache write 1.25×/2×, cache read 0.1×. */
export function weightedTokens(u: Usage, model?: string): number {
  const base =
    (u.input ?? 0) +
    5 * (u.output ?? 0) +
    1.25 * (u.cacheWrite5m ?? 0) +
    2 * (u.cacheWrite1h ?? 0) +
    0.1 * (u.cacheRead ?? 0);
  return base * modelWeight(model);
}

/** Cache hit rate (% of prompt tokens served from cache), or null when there are no prompt tokens. */
export function cacheHitRate(u: Usage): number | null {
  const read = u.cacheRead ?? 0;
  const denom = (u.input ?? 0) + read + (u.cacheWrite5m ?? 0) + (u.cacheWrite1h ?? 0);
  return denom > 0 ? (read / denom) * 100 : null;
}

export interface QuotaWindowEst {
  name: string;
  spanHours: number;
  scope?: string;
  usedPct: number;
  resetsAt?: string;
  elapsedPct?: number;
  projectedPct?: number;
  runOutAt?: string;
  windowTokens?: number;
  windowWeighted?: number;
  windowReports?: number;
  windowObservedPct?: number;
  weightedPerPct?: number;
  estTokensPerPct?: number;
  estWindowTokens?: number;
  estRemainingTokens?: number;
  method?: string;
  samples?: number;
}

export interface QuotaAccountBalance {
  amount?: number;
  spent?: number;
  currency: string;
}

export interface QuotaAccount {
  account: string;
  label: string;
  providers?: string[];
  kind: string;
  source?: string;
  updatedAt?: string;
  stale?: boolean;
  error?: string;
  balance?: QuotaAccountBalance;
  windows?: QuotaWindowEst[];
}

/** A host's answer to GET /api/usage/quota, stamped with the host it came from. */
export interface HostUsageQuota {
  hostId: string;
  host: string;
  accounts: QuotaAccount[];
}

export function decodeUsageQuota(raw: unknown, hostId: string, host: string): HostUsageQuota {
  const j = (raw && typeof raw === "object" ? raw : {}) as { accounts?: unknown };
  const accounts = Array.isArray(j.accounts) ? (j.accounts as QuotaAccount[]) : [];
  return { hostId, host, accounts };
}

/** A host-stamped quota account for display on Settings → Usage. */
export interface DisplayQuotaAccount extends QuotaAccount {
  hostId: string;
  host: string;
  key: string;
  /** the account's id on each host that has it: several for a linked one (decision 0056) */
  on: Record<string, string>;
  /** its provider ids on each of those hosts */
  providersOn: Record<string, string[]>;
  /** those hosts' names */
  hosts: string[];
}

/** The link of a host's provider, or of a host's quota account (the link of any provider on it); none when it stands
 *  alone. */
export type LinkOf = (hostId: string, by: "provider" | "account", id: string) => string | undefined;

export function linkOfUsage(quotas: readonly HostUsageQuota[], accounts: readonly LinkedAccount[]): LinkOf {
  const providers = (hostId: string, account: string) => quotas.find((h) => h.hostId === hostId)?.accounts.find((a) => a.account === account)?.providers ?? [];
  return (hostId, by, id) => (by === "provider" ? [id] : providers(hostId, id)).map((p) => accountOf(accounts, hostId as HostId, p)?.link).find(Boolean);
}

/** One entry per account. A linked account shows the first host's fresh reading, as its quota does everywhere
 *  (linked.ts mergeQuotas); what Fyr saw it use is what its hosts saw together. */
export function flattenQuotaAccounts(hosts: HostUsageQuota[], linkOf?: LinkOf): DisplayQuotaAccount[] {
  const out = new Map<string, DisplayQuotaAccount[]>();
  for (const h of hosts) {
    for (const a of h.accounts ?? []) {
      const key = `${h.hostId}/${a.account}`;
      const link = linkOf?.(h.hostId, "account", a.account);
      const id = link ? `link:${link}` : key;
      out.set(id, [...(out.get(id) ?? []), { ...a, hostId: h.hostId, host: h.host, key: id, on: { [h.hostId]: a.account }, providersOn: { [h.hostId]: a.providers ?? [] }, hosts: [h.host] }]);
    }
  }
  const figures = (a: QuotaAccount) => !!(a.windows?.length || a.balance);
  return [...out.values()].map((all) => {
    if (all.length === 1) return all[0];
    const best = all.find((a) => figures(a) && !a.stale && !a.error) ?? all.find(figures) ?? all[0];
    const rest = all.filter((a) => a !== best);
    return {
      ...best,
      windows: best.windows?.map((w) => rest.reduce((x, a) => joinSeen(x, a.windows?.find((y) => y.name === w.name)), w)),
      on: Object.assign({}, ...all.map((a) => a.on)) as Record<string, string>,
      providersOn: Object.assign({}, ...all.map((a) => a.providersOn)) as Record<string, string[]>,
      hosts: [...new Set(all.map((a) => a.host))],
    };
  });
}

/** What two hosts saw of one window. The tokens add up. So do the tokens per percent, when both read them off this
 *  window alone: each host divided its own tokens by the whole account's percent. An estimate over many readings
 *  already leaves out what ran elsewhere, so there the larger one holds. */
function joinSeen(a: QuotaWindowEst, b: QuotaWindowEst | undefined): QuotaWindowEst {
  if (!b) return a;
  const add = (x?: number, y?: number) => (x === undefined && y === undefined ? undefined : (x ?? 0) + (y ?? 0));
  const est = a.method === "window" && b.method === "window" ? add : (x?: number, y?: number) => (x === undefined && y === undefined ? undefined : Math.max(x ?? 0, y ?? 0));
  const perPct = est(a.estTokensPerPct, b.estTokensPerPct);
  return {
    ...a,
    method: a.method ?? b.method,
    windowTokens: add(a.windowTokens, b.windowTokens),
    windowWeighted: add(a.windowWeighted, b.windowWeighted),
    windowReports: add(a.windowReports, b.windowReports),
    windowObservedPct: add(a.windowObservedPct, b.windowObservedPct),
    weightedPerPct: est(a.weightedPerPct, b.weightedPerPct),
    estTokensPerPct: perPct,
    // the whole and what is left follow from it and the percent that shows, not from the other host's older percent
    estWindowTokens: perPct === undefined ? undefined : perPct * 100,
    estRemainingTokens: perPct === undefined ? undefined : Math.round(perPct * Math.max(0, 100 - a.usedPct)),
  };
}

/** Estimated % of short (e.g. 5 h) and long (e.g. 7 d) quota windows for any slice of usage. */
export interface QuotaShareEst {
  short?: { name: string; pct: number; pooled?: boolean };
  long?: { name: string; pct: number; pooled?: boolean };
}

interface AcctCalib {
  short?: { name: string; wPerPct: number };
  long?: { name: string; wPerPct: number };
}

/** Builds per-account calibration lookup by host and account (shortest <=24 h window and longest >24 h window); a linked
 *  account's hosts share one entry. Unscoped windows are preferred over model-scoped windows when both are calibrated. */
export function buildQuotaCalib(hosts: HostUsageQuota[], linkOf?: LinkOf): Map<string, AcctCalib> {
  const map = new Map<string, AcctCalib>();
  for (const a of flattenQuotaAccounts(hosts, linkOf)) {
    const ws = (a.windows ?? []).filter((w) => (w.weightedPerPct ?? 0) > 0 && w.spanHours > 0);
    if (!ws.length) continue;
    const pick = (list: QuotaWindowEst[], longest: boolean) => {
      if (!list.length) return undefined;
      const unscoped = list.filter((w) => !w.scope);
      const pool = unscoped.length ? unscoped : list;
      const chosen = pool.reduce((best, cur) => (longest ? (cur.spanHours > best.spanHours ? cur : best) : cur.spanHours < best.spanHours ? cur : best));
      return { name: chosen.name, wPerPct: chosen.weightedPerPct! };
    };
    const short = pick(ws.filter((w) => w.spanHours <= 24), false);
    const long = pick(ws.filter((w) => w.spanHours > 24), true);
    const calib = { short, long };
    if (short || long) for (const [host, account] of Object.entries(a.on)) map.set(`${host}/${account}`, calib);
  }
  return map;
}

/** Estimates the short (e.g. 5 h) and long (e.g. 7 d) quota % for a slice's per-account weighted tokens.
 *  For a single account this is exact (`w / wPerPct`); across multiple accounts it pools the touched accounts'
 *  capacities (`sum(w) / sum(wPerPct)`) and marks `pooled: true`. */
export function estimateQuotaShare(byAccount: Record<string, number>, calib: Map<string, AcctCalib>): QuotaShareEst {
  if (!calib.size) return {};
  const calc = (which: "short" | "long") => {
    let sumW = 0;
    let sumRate = 0;
    const seen = new Set<AcctCalib>(); // a linked account counts once, whichever of its hosts used it
    let name = "";
    for (const [k, w] of Object.entries(byAccount)) {
      if (w <= 0) continue;
      const a = calib.get(k);
      const c = a?.[which];
      if (!a || !c) continue;
      sumW += w;
      if (!seen.has(a)) sumRate += c.wPerPct;
      seen.add(a);
      if (!name) name = c.name;
    }
    if (!seen.size || sumRate <= 0) return undefined;
    return { name, pct: sumW / sumRate, pooled: seen.size > 1 };
  };
  return { short: calc("short"), long: calc("long") };
}

/** Formats an estimated quota percentage cleanly: "<0.1%", "1.4%", "61%", or "2.4×" at >= 200%. */
export function formatQuotaPct(pct: number): string {
  if (!Number.isFinite(pct) || pct <= 0) return "0%";
  if (pct < 0.05) return "<0.1%";
  if (pct < 10) return `${pct.toFixed(1).replace(/\.0$/, "")}%`;
  if (pct < 200) return `${Math.round(pct)}%`;
  return `${(pct / 100).toFixed(1).replace(/\.0$/, "")}×`;
}

/** "~61% of 7 d" or "~2.4× 7 d" */
export function formatQuotaTag(est: { name: string; pct: number }): string {
  const s = formatQuotaPct(est.pct);
  return s.endsWith("×") ? `~${s} ${est.name}` : `~${s} of ${est.name}`;
}

/** Picks the primary quota figure to show on a row or chart: 5 h for Today, 7 d for multi-day ranges (falling back to
 *  whichever window is calibrated). */
export function primaryQuotaEst(est: QuotaShareEst, range: UsageRange): { name: string; pct: number; pooled?: boolean } | undefined {
  return range === "today" ? (est.short ?? est.long) : (est.long ?? est.short);
}

/** Compact day label for axis ticks ("Mon", "Dec 3"). */
export function shortDayLabel(isoDay: string, todayIso: string): string {
  if (isoDay === todayIso) return "Today";
  const d = new Date(`${isoDay}T12:00:00`);
  if (Number.isNaN(d.getTime())) return isoDay;
  return d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

/** Compact weekday label for 7-day range ("Mon", "Tue", "Today"). */
export function weekdayLabel(isoDay: string, todayIso: string): string {
  if (isoDay === todayIso) return "Today";
  const d = new Date(`${isoDay}T12:00:00`);
  if (Number.isNaN(d.getTime())) return isoDay;
  return d.toLocaleDateString(undefined, { weekday: "short" });
}

/** Computes weighted overhead tokens for an OverheadLine, scaled by the range's average model weight. */
export function overheadWeighted(l: OverheadLine, avgModelWeight = 1): number {
  const k = l.kinds;
  const base = (k.input ?? 0) + 5 * (k.output ?? 0) + 1.5 * (k.cacheWrite ?? 0) + 0.1 * (k.cacheRead ?? 0);
  return base * avgModelWeight;
}

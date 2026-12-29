/** V0.usage-page, V0.usage-quota (decision 0041): Settings → Usage, one page on the desktop and the phone.
 *  Shows live provider quotas with pacing and estimated tokens-per-quota, range KPIs with estimated % of hourly and
 *  weekly quotas, token mix, interactive hourly/daily activity, sortable breakdown, and Fyr's own footprint. */
import { useEffect, useRef, useState } from "preact/hooks";
import type { Api } from "../api/index.ts";
import { Empty, Group, LoadError, Row, Seg, Skeleton } from "./settings-rows.tsx";
import { useLinkedAccounts } from "../features/providers/quota-ui.tsx";
import { UsageBars } from "../features/providers/usage-ui.tsx";
import { Button } from "../ui/index.ts";
import { relTime, untilLabel } from "../ui/format.ts";
import { money } from "../features/providers/quota.ts";
import {
  BYS,
  RANGES,
  buildQuotaCalib,
  cacheHitRate,
  estimateQuotaShare,
  filterOf,
  flattenQuotaAccounts,
  linkOfUsage,
  formatQuotaPct,
  formatQuotaTag,
  globalWhere,
  localDay,
  mergeOverhead,
  mergeUsage,
  overheadKinds,
  overheadRows,
  overheadWeighted,
  ownCallsFoot,
  perDay,
  perHostWhere,
  primaryQuotaEst,
  rangeDays,
  shortDayLabel,
  todayHours,
  todayRange,
  tokens,
  weekdayLabel,
  weightedTokens,
  type DisplayQuotaAccount,
  type HostOverhead,
  type HostUsage,
  type HostUsageQuota,
  type QuotaShareEst,
  type QuotaWindowEst,
  type UsageBy,
  type UsageFilter,
  type UsageRange,
  type UsageRow,
} from "../features/providers/usage.ts";
import { useFront } from "../app/front.ts";

interface Loaded {
  by: HostUsage[];
  days: HostUsage[];
  hours: HostUsage[];
  sources: HostUsage[];
  overhead: HostOverhead[];
  quotas: HostUsageQuota[];
  failed: string[];
}

type UsageApi = Partial<Pick<Api, "usage" | "usageOverhead" | "usageQuota">>;
type MetricMode = "tokens" | "quota";

const QUICK_BYS: UsageBy[] = ["model", "project", "thread", "account", "source"];
const MORE_BYS: UsageBy[] = ["provider", "trigger", "part", "billing", "host"];

function useUsage(api: UsageApi, range: UsageRange, by: UsageBy, filter: UsageFilter | null, now: number) {
  const [st, setSt] = useState<{ data: Loaded | null; err: string | null; key: string }>({ data: null, err: null, key: "" });
  const [tick, setTick] = useState(0);
  const days = rangeDays(range, now);
  const from = days[0];
  const to = days[days.length - 1];
  const key = `${range}|${by}|${from}|${tick}|${filter ? `${filter.key}=${JSON.stringify(filter.hosts)}` : ""}`;
  // The shell may hand a new api object on each render: the read follows the query, never the object's identity,
  // or every answer would start the next read.
  const apiRef = useRef(api);
  apiRef.current = api;
  const filterRef = useRef(filter);
  filterRef.current = filter;
  useEffect(() => {
    const a = apiRef.current;
    if (!a.usage) return;
    const read = a.usage.bind(a);
    const f = filterRef.current;
    const where = globalWhere(f);
    const only = perHostWhere(f);
    let live = true;
    // Include `account` in each rollup so every row and chart bar attributes accurately to its account's quota.
    const byGroup = by === "host" || by === "account" ? ["account"] : [by, "account"];
    const noneOv = Promise.resolve({ hosts: [] as HostOverhead[], failed: [] as string[] });
    const noneQ = Promise.resolve({ hosts: [] as HostUsageQuota[], failed: [] as string[] });
    const noneH = Promise.resolve({ hosts: [] as HostUsage[], failed: [] as string[] });
    // The overhead is of the turns: a filter on a model or a part (not a turn's) shows none.
    const ov = a.usageOverhead && !(f && (f.key === "model" || f.key === "part")) ? a.usageOverhead.bind(a)({ from, to, group: [], where }, only) : noneOv;
    const qt = a.usageQuota ? a.usageQuota.bind(a)() : noneQ;
    const hr = range === "today" ? read({ ...todayRange(now), group: ["hour", "account"], where }, only) : noneH;
    Promise.all([
      read({ from, to, group: byGroup, where }, only),
      read({ from, to, group: ["day", "account"], where }, only),
      read({ from, to, group: ["source", "account"], where }, only),
      hr,
      ov,
      qt,
    ])
      .then(([x, d, s, h, o, q]) => {
        if (!live) return;
        setSt({
          data: {
            by: x.hosts,
            days: d.hosts,
            hours: h.hosts,
            sources: s.hosts,
            overhead: o.hosts,
            quotas: q.hosts,
            failed: [...new Set([...x.failed, ...d.failed, ...s.failed, ...h.failed, ...o.failed, ...q.failed])],
          },
          err: null,
          key,
        });
      })
      .catch((e: unknown) => live && setSt({ data: null, err: e instanceof Error ? e.message : "The hosts did not answer", key }));
    return () => {
      live = false;
    };
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps -- key names the range, the grouping, the filter and the retry
  return { ...st, loading: st.key !== key, days, retry: () => setTick((t) => t + 1) };
}

function paceInfo(w: QuotaWindowEst, now: number): { label: string; detail?: string; hot: boolean } {
  if (w.usedPct >= 100) return { label: "Used up", hot: true };
  if (w.runOutAt) {
    const u = untilLabel(w.runOutAt, now);
    return { label: "Fast pace", detail: u ? `runs out ${u}` : `projected ~${formatQuotaPct(w.projectedPct ?? 0)}`, hot: true };
  }
  if ((w.projectedPct ?? 0) > 105) return { label: "Fast pace", detail: `projected ~${formatQuotaPct(w.projectedPct!)}`, hot: true };
  if ((w.projectedPct ?? 0) >= 80) return { label: "On pace", detail: `projected ~${formatQuotaPct(w.projectedPct!)}`, hot: false };
  if ((w.projectedPct ?? 0) > 0) return { label: "Under pace", detail: `projected ~${formatQuotaPct(w.projectedPct!)}`, hot: false };
  if (w.usedPct >= 80) return { label: "Running low", hot: true };
  return { label: "Headroom", hot: false };
}

function windowCapacityItems(w: QuotaWindowEst): { label?: string; value: string }[] {
  const out: { label?: string; value: string }[] = [];
  if (w.windowTokens) out.push({ value: tokens(w.windowTokens), label: "in window" });
  if (w.estWindowTokens && w.estTokensPerPct) {
    out.push({ label: "est.", value: `~${tokens(w.estWindowTokens)} / ${w.name}` });
    out.push({ value: `~${tokens(w.estTokensPerPct)} / 1%` });
    if (w.estRemainingTokens && w.usedPct < 100) out.push({ value: `~${tokens(w.estRemainingTokens)}`, label: "left" });
    if (w.method === "samples" && w.windowObservedPct && w.usedPct >= 5 && w.windowObservedPct < w.usedPct * 0.78) {
      out.push({ label: "Fyr saw", value: `~${Math.round(w.windowObservedPct)}% of ${Math.round(w.usedPct)}%` });
    }
  } else if (w.usedPct < 2) {
    out.push({ label: w.windowTokens ? "needs ~2% used to estimate capacity" : "no usage in this window yet", value: "" });
  } else {
    out.push({ label: "no Fyr turns in this window yet", value: "" });
  }
  return out;
}

function readAge(updatedAt: string | undefined, source: string | undefined, now: number): string {
  if (!updatedAt) return "";
  const ms = Date.parse(updatedAt);
  const fresh = Number.isFinite(ms) && now - ms < 45_000;
  const when = fresh ? "just now" : `${relTime(updatedAt, now)} ago`;
  return source === "session" ? `from last run · ${when}` : fresh ? "just now" : `read ${when}`;
}

function windowMethodTitle(w: QuotaWindowEst): string {
  const lines = [`${w.name}: ${Math.round(w.usedPct * 10) / 10}% used`];
  if (w.elapsedPct) lines.push(`${Math.round(w.elapsedPct)}% of window elapsed`);
  if (w.projectedPct) lines.push(`Linear projection at reset: ~${formatQuotaPct(w.projectedPct)}`);
  if (w.method === "samples") lines.push(`Calibrated from ${w.samples} quota intervals (weighted: 1× in, 5× out, 1.25–2× cache write, 0.1× cache read)`);
  else if (w.method === "window") lines.push("Estimated from this window's tokens and current % (refines as more quota readings arrive)");
  else if (w.method === "previous") lines.push("Estimated from the previous cycle (current window recently reset)");
  lines.push("Usage outside Fyr lowers the estimated tokens per quota.");
  return lines.join("\n");
}

/** Live quota meters, pacing markers, and calibrated tokens-per-quota per account. */
function QuotasGroup({
  accounts,
  multiHost,
  now,
  filter,
  onPickAccount,
}: {
  accounts: DisplayQuotaAccount[];
  multiHost: boolean;
  now: number;
  filter: UsageFilter | null;
  onPickAccount(a: DisplayQuotaAccount): void;
}) {
  if (!accounts.length) return null;
  // Narrow visible quota cards when the page is filtered to a specific host, account, or provider.
  const shown = accounts.filter((a) => {
    if (!filter) return true;
    if (filter.key === "host") return Object.keys(a.on).some((h) => h in filter.hosts);
    if (filter.key === "account") return Object.entries(a.on).some(([h, id]) => filter.hosts[h] === id);
    if (filter.key === "provider") return Object.entries(a.providersOn).some(([h, ids]) => ids.includes(filter.hosts[h] ?? ""));
    return true;
  });
  if (!shown.length) return null;

  return (
    <Group
      title="Quotas & capacity"
      foot="Live provider windows with linear pace markers (tick = time elapsed) and estimated token budgets from what Fyr has seen."
      how="Token capacity is calibrated per account by pairing provider quota % with Fyr's ledger using quota weights (input 1×, output 5×, cache write 1.25×/2×, cache read 0.1×; Opus 1.67×, Haiku/Flash 0.33×). Multiple quota readings over time filter out sessions run outside Fyr; until then, Fyr estimates from the current window."
    >
      {shown.map((a) => {
        const ws = a.windows ?? [];
        const age = readAge(a.updatedAt, a.source, now);
        const isFiltered = filter?.key === "account" && Object.entries(a.on).some(([h, id]) => filter.hosts[h] === id);
        const canFilter = ws.length > 0 || !!a.balance;
        return (
          <div key={a.key} class="sr col ug-qa" data-account={a.account}>
            <div class="ug-qah">
              <div class="ug-qat">
                {canFilter && !isFiltered ? (
                  <button type="button" class="ug-qab" onClick={() => onPickAccount(a)} title={`Filter usage to ${a.label}`}>
                    <span class="sr-t">{a.label}</span>
                  </button>
                ) : (
                  <span class="sr-t">{a.label}</span>
                )}
                {multiHost && a.hosts.map((h) => <span key={h} class="bdhost">{h}</span>)}
                {isFiltered && <span class="tag">filtered</span>}
                {a.stale && <span class="tag">stale</span>}
              </div>
              <span class="ug-qam">
                {a.balance && (
                  <span class="ug-qbal">
                    {a.balance.amount !== undefined ? `${money(a.balance.amount, a.balance.currency)} left` : a.balance.spent !== undefined ? `${money(a.balance.spent, a.balance.currency)} spent` : ""}
                  </span>
                )}
                {age && <span class="ug-qage">{age}</span>}
              </span>
            </div>
            {a.error && !ws.length && !a.balance && <div class="sr-d">{a.error}</div>}
            {ws.length > 0 && (
              <div class="ug-qws">
                {ws.map((w) => {
                  const pct = Math.max(0, Math.min(100, w.usedPct));
                  const reset = untilLabel(w.resetsAt, now);
                  const pace = paceInfo(w, now);
                  const hot = w.usedPct >= 80 || pace.hot;
                  const hasTick = (w.elapsedPct ?? 0) > 2 && (w.elapsedPct ?? 0) < 98;
                  const items = windowCapacityItems(w);
                  return (
                    <div key={w.name} class="ug-qw" title={windowMethodTitle(w)}>
                      <div class="ug-qwh">
                        <span class="ug-qwn">{w.name}</span>
                        <span class="ug-qwr">
                          {reset && <span>resets {reset}</span>}
                          <span class={pace.hot ? "ug-pace hot" : "ug-pace"}>
                            {pace.label}
                            {pace.detail ? ` · ${pace.detail}` : ""}
                          </span>
                        </span>
                        <span class={`ug-qwp mono${hot ? " hot" : ""}`}>{Math.round(w.usedPct)}%</span>
                      </div>
                      <div class="ug-qbar" aria-hidden="true">
                        <i class={hot ? "hot" : undefined} style={{ width: `${pct > 0 ? Math.max(1.5, pct) : 0}%` }} />
                        {hasTick && <b class="ug-qtick" style={{ left: `${w.elapsedPct}%` }} />}
                      </div>
                      <div class="ug-qwc">
                        {items.map((it, idx) => (
                          <span key={idx} class="ug-qci">
                            {it.label && it.value && it.label === "est." ? (
                              <>
                                <span>est.</span> <b>{it.value}</b>
                              </>
                            ) : it.label && it.value && it.label === "Fyr saw" ? (
                              <>
                                <span>Fyr saw</span> <b>{it.value}</b>
                              </>
                            ) : it.value ? (
                              <>
                                <b>{it.value}</b>
                                {it.label && <> {it.label}</>}
                              </>
                            ) : (
                              <span>{it.label}</span>
                            )}
                          </span>
                        ))}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        );
      })}
    </Group>
  );
}

/** Proportional 4-segment bar showing raw token split or quota-weighted split across token kinds. */
function TokenMix({
  total,
  mode,
}: {
  total: { input: number; output: number; cacheRead: number; cacheWrite5m: number; cacheWrite1h: number; total: number };
  mode: MetricMode;
}) {
  const cw = total.cacheWrite5m + total.cacheWrite1h;
  const parts =
    mode === "quota"
      ? [
          { id: "out", label: "Output", v: total.output * 5, raw: total.output },
          { id: "cw", label: "Cache write", v: total.cacheWrite5m * 1.25 + total.cacheWrite1h * 2, raw: cw },
          { id: "in", label: "Input", v: total.input, raw: total.input },
          { id: "cr", label: "Cache read", v: total.cacheRead * 0.1, raw: total.cacheRead },
        ]
      : [
          { id: "out", label: "Output", v: total.output, raw: total.output },
          { id: "in", label: "Input", v: total.input, raw: total.input },
          { id: "cw", label: "Cache write", v: cw, raw: cw },
          { id: "cr", label: "Cache read", v: total.cacheRead, raw: total.cacheRead },
        ];
  const sum = parts.reduce((n, p) => n + p.v, 0);
  if (sum <= 0) return null;
  const pct = (v: number) => {
    const p = (v / sum) * 100;
    return p > 0 && p < 1 ? "<1%" : `${Math.round(p)}%`;
  };
  return (
    <div class="ug-mix">
      <div class="ug-mixh">
        <span class="ug-mixt">{mode === "quota" ? "Estimated quota weight by kind" : "Token mix by kind"}</span>
      </div>
      <div class="ug-mixb" aria-hidden="true">
        {parts.map((p) => (p.v > 0 ? <i key={p.id} class={`k-${p.id}`} style={{ width: `${Math.max(1, (p.v / sum) * 100)}%` }} /> : null))}
      </div>
      <div class="ug-mixl">
        {parts.map((p) => (
          <span key={p.id} class="ug-mixi">
            <i class={`k-${p.id}`} aria-hidden="true" />
            <span>{p.label}</span>
            <b class="tnum">{mode === "quota" ? pct(p.v) : tokens(p.raw)}</b>
          </span>
        ))}
      </div>
    </div>
  );
}

function rowMeta(r: UsageRow): string {
  const parts: string[] = [];
  if (r.output) parts.push(`Out ${tokens(r.output)}`);
  if (r.input) parts.push(`in ${tokens(r.input)}`);
  const hit = cacheHitRate(r);
  if (r.cacheRead || r.cacheWrite5m || r.cacheWrite1h) {
    parts.push(`cache ${tokens(r.cacheRead)}${hit !== null ? ` (${Math.round(hit)}% hit)` : ""}`);
  }
  if (r.reports) parts.push(`${r.reports.toLocaleString()} ${r.reports === 1 ? "turn" : "turns"}`);
  return parts.join(" · ") || "No tokens";
}

function quotaTooltip(est: QuotaShareEst): string {
  const parts: string[] = [];
  if (est.short) parts.push(formatQuotaTag(est.short));
  if (est.long) parts.push(formatQuotaTag(est.long));
  if (!parts.length) return "";
  const pooled = est.short?.pooled || est.long?.pooled;
  return `Est. quota: ${parts.join(" · ")}${pooled ? " (combined across accounts)" : ""}`;
}

/** A row: the name, share of range, breakdown with cache hit rate & turns, bar, total tokens, and estimated quota %. */
function UsageItem({
  r,
  maxVal,
  rangeTotal,
  mode,
  range,
  est,
  onPick,
  action,
}: {
  r: UsageRow;
  maxVal: number;
  rangeTotal: number;
  mode: MetricMode;
  range: UsageRange;
  est: QuotaShareEst;
  onPick?(): void;
  action: string;
}) {
  const { phone } = useFront();
  const val = mode === "quota" ? r.weighted : r.total;
  const share = rangeTotal > 0 ? Math.round((val / rangeTotal) * 1000) / 10 : 0;
  const primaryEst = primaryQuotaEst(est, range);
  const qtTip = quotaTooltip(est);
  const endTip = [`${r.total.toLocaleString()} tokens (${share}% of range)`, qtTip, onPick ? `${phone ? "Tap" : "Click"} to ${action}` : ""].filter(Boolean).join("\n");
  const primaryText = mode === "quota" && primaryEst ? formatQuotaTag(primaryEst) : tokens(r.total);
  const secondaryText = mode === "quota" && primaryEst ? tokens(r.total) : primaryEst ? formatQuotaTag(primaryEst) : `${share}%`;
  return (
    <Row
      class="ug-r"
      title={
        <span class="ug-rt">
          <span class="ell">{r.label}</span>
          {r.sub && <span class="bdhost">{r.sub}</span>}
          {share > 0 && <span class="ug-sh">{share < 1 ? "<1%" : `${Math.round(share)}%`}</span>}
        </span>
      }
      onClick={onPick}
      data={{ row: r.id }}
      desc={
        <>
          <span class="ug-rd">{rowMeta(r)}</span>
          <span class="ug-bar" aria-hidden="true">
            <i style={{ width: `${Math.max(1, Math.round((val / Math.max(1, maxVal)) * 100))}%` }} />
          </span>
        </>
      }
      end={
        <span class="ug-end" title={endTip}>
          <b class="ug-n">{primaryText}</b>
          <span class="ug-sub">{secondaryText}</span>
        </span>
      }
    />
  );
}

function Rows({
  rows,
  empty,
  mode,
  range,
  calib,
  pick,
  action,
}: {
  rows: UsageRow[];
  empty: string;
  mode: MetricMode;
  range: UsageRange;
  calib: ReturnType<typeof buildQuotaCalib>;
  pick?(r: UsageRow): (() => void) | undefined;
  action: string;
}) {
  if (!rows.length) return <Empty text={empty} />;
  const sorted = [...rows].sort((a, b) => (mode === "quota" ? b.weighted - a.weighted : b.total - a.total) || b.total - a.total || a.label.localeCompare(b.label));
  const vals = sorted.map((r) => (mode === "quota" ? r.weighted : r.total));
  const maxVal = Math.max(1, ...vals);
  const rangeTotal = vals.reduce((n, v) => n + v, 0);
  return (
    <>
      {sorted.slice(0, 50).map((r) => (
        <UsageItem
          key={r.id}
          r={r}
          maxVal={maxVal}
          rangeTotal={rangeTotal}
          mode={mode}
          range={range}
          est={estimateQuotaShare(r.byAccount, calib)}
          onPick={pick?.(r)}
          action={action}
        />
      ))}
      {sorted.length > 50 && <Row class="ug-more" desc={`${sorted.length - 50} more, each smaller than these`} />}
    </>
  );
}

function axisTicks(n: number, range: UsageRange): number[] {
  if (n <= 1) return n === 1 ? [0] : [];
  if (range === "7d" && n <= 7) return Array.from({ length: n }, (_, i) => i);
  if (range === "today") {
    const step = n > 14 ? 6 : n > 8 ? 3 : 2;
    const out: number[] = [];
    for (let i = 0; i < n; i += step) out.push(i);
    if (out[out.length - 1] !== n - 1 && n - 1 - out[out.length - 1] >= 2) out.push(n - 1);
    return out;
  }
  const step = Math.max(1, Math.floor((n - 1) / 3));
  return [...new Set([0, step, step * 2, n - 1])];
}

export function UsagePage({ api, now, onOpenThread }: { api: UsageApi; now: number; onOpenThread?(id: string): void }) {
  const [range, setRange] = useState<UsageRange>("7d");
  const [by, setBy] = useState<UsageBy>("model");
  const [mode, setMode] = useState<MetricMode>("tokens");
  const [filter, setFilter] = useState<UsageFilter | null>(null);
  const [activeBar, setActiveBar] = useState<number | null>(null);
  const u = useUsage(api, range, by, filter, now);
  const linked = useLinkedAccounts();

  useEffect(() => {
    setActiveBar(null);
  }, [range, filter]);

  if (!api.usage) return <Empty text="This host cannot read usage." />;
  const byLabel = (k: UsageBy) => BYS.find((b) => b.value === k)?.label ?? k;

  const toolbar = (hasCalib: boolean, activeMode: MetricMode) => (
    <div class="ug-ctrl">
      <div class="ug-ctrl-row">
        <Seg<UsageRange> value={range} label="Range" options={RANGES} onChange={setRange} />
        {hasCalib && (
          <Seg<MetricMode>
            value={activeMode}
            label="Chart and sort metric"
            options={[
              { value: "tokens", label: "Tokens" },
              { value: "quota", label: "Est. quota" },
            ]}
            onChange={setMode}
          />
        )}
      </div>
      {filter && (
        <div class="ug-flt">
          <span>
            Filtered: <b>{byLabel(filter.key)}</b> · {filter.label}
          </span>
          <Button size="sm" class="btn sm" onClick={() => setFilter(null)}>
            Show all
          </Button>
        </div>
      )}
    </div>
  );

  if (u.err) return <>{toolbar(false, "tokens")}<LoadError text={u.err} onRetry={u.retry} /></>;
  if (!u.data) return <>{toolbar(false, "tokens")}<Skeleton rows={6} label="Reading usage" /></>;

  const d = u.data;
  const linkOf = linkOfUsage(d.quotas, linked);
  const accounts = flattenQuotaAccounts(d.quotas, linkOf);
  const multiHost = d.quotas.length > 1 || d.days.length > 1;
  const calib = buildQuotaCalib(d.quotas, linkOf);
  const hasCalib = calib.size > 0;
  const activeMode: MetricMode = hasCalib ? mode : "tokens";

  const dayRows = mergeUsage(d.days, "day");
  const sum = (k: keyof Pick<UsageRow, "input" | "output" | "cacheRead" | "cacheWrite5m" | "cacheWrite1h" | "thinking" | "total" | "weighted" | "reports">) =>
    dayRows.reduce((n, r) => n + r[k], 0);
  const totalByAccount: Record<string, number> = {};
  for (const r of dayRows) {
    for (const [k, v] of Object.entries(r.byAccount)) totalByAccount[k] = (totalByAccount[k] ?? 0) + v;
  }
  const total = {
    input: sum("input"),
    output: sum("output"),
    cacheRead: sum("cacheRead"),
    cacheWrite5m: sum("cacheWrite5m"),
    cacheWrite1h: sum("cacheWrite1h"),
    thinking: sum("thinking"),
    total: sum("total"),
    weighted: sum("weighted"),
    reports: sum("reports"),
  };
  const totalQuota = estimateQuotaShare(totalByAccount, calib);
  const hitRate = cacheHitRate(total);
  const fyr = overheadRows(d.sources);
  const fyrTotal = fyr.reduce((n, r) => n + r.total, 0);
  const fyrWeighted = fyr.reduce((n, r) => n + r.weighted, 0);
  const fyrByAccount: Record<string, number> = {};
  for (const r of fyr) {
    for (const [k, v] of Object.entries(r.byAccount)) fyrByAccount[k] = (fyrByAccount[k] ?? 0) + v;
  }
  const fyrQuota = estimateQuotaShare(fyrByAccount, calib);
  const todayIso = localDay(new Date(now));

  // Build activity bars: hourly for Today, daily for 7d / 30d / 90d.
  const buckets =
    range === "today"
      ? todayHours(d.hours, now).map((h) => ({
          at: h.at,
          tick: h.at,
          total: h.total,
          weighted: h.weighted,
          reports: h.reports,
          input: h.input,
          output: h.output,
          cacheRead: h.cacheRead,
          cacheWrite: h.cacheWrite,
          byAccount: h.byAccount,
          now: h.now,
        }))
      : perDay(d.days, u.days).map((x) => ({
          at: x.day,
          tick: range === "7d" ? weekdayLabel(x.day, todayIso) : shortDayLabel(x.day, todayIso),
          total: x.total,
          weighted: x.weighted,
          reports: x.reports,
          input: x.input,
          output: x.output,
          cacheRead: x.cacheRead,
          cacheWrite: x.cacheWrite,
          byAccount: x.byAccount,
          now: x.day === todayIso,
        }));

  const barMetric = (b: (typeof buckets)[number]) => (activeMode === "quota" ? b.weighted : b.total);
  const bars = buckets.map((b) => {
    const est = primaryQuotaEst(estimateQuotaShare(b.byAccount, calib), range);
    const qStr = est ? ` · ${formatQuotaTag(est)}` : "";
    return {
      at: b.at,
      tick: b.tick,
      total: barMetric(b),
      now: b.now,
      title: `${b.at}: ${tokens(b.total)} tokens${qStr}${b.reports ? ` · ${b.reports} turns` : ""}`,
    };
  });
  const ticks = axisTicks(buckets.length, range);
  const inspected = activeBar !== null && buckets[activeBar] ? buckets[activeBar] : null;
  const peak = buckets.length ? buckets.reduce((best, b) => (barMetric(b) > barMetric(best) ? b : best)) : null;
  const shownBucket = inspected ?? (peak && peak.total > 0 ? peak : null);
  const shownBucketEst = shownBucket ? primaryQuotaEst(estimateQuotaShare(shownBucket.byAccount, calib), range) : undefined;

  const pick = (k: UsageBy) => (r: UsageRow) => {
    if (k === "thread") return onOpenThread ? () => onOpenThread(r.id) : undefined;
    const f = filterOf(k, r);
    return f ? () => setFilter(f) : undefined;
  };
  const pickAccount = (a: DisplayQuotaAccount) => {
    setFilter({ key: "account", label: multiHost ? `${a.label} (${a.hosts.join(", ")})` : a.label, hosts: a.on, global: false });
    if (by === "account") setBy("model");
  };

  // Primary & secondary quota lines for the Overview KPI card.
  const qPrimary = primaryQuotaEst(totalQuota, range);
  const qSecondary = range === "today" ? totalQuota.long : totalQuota.short;
  const daysCount = Math.max(1, u.days.length);
  const avgModelWeight = weightedTokens(total) > 0 ? total.weighted / weightedTokens(total) : 1;

  const availableQuickBys = QUICK_BYS.filter((k) => k !== filter?.key);
  const availableMoreBys = MORE_BYS.filter((k) => k !== filter?.key);
  const isMoreBy = availableMoreBys.includes(by);

  const fyrOwnQuota = primaryQuotaEst(fyrQuota, range);
  const fyrOwnQuotaShare = total.weighted > 0 ? Math.round((fyrWeighted / total.weighted) * 1000) / 10 : 0;
  const fyrFoot = `${ownCallsFoot(fyrTotal, total.total)}${
    fyrTotal > 0 && total.weighted > 0
      ? ` Est. ${fyrOwnQuotaShare}% of quota weight${fyrOwnQuota ? ` (${formatQuotaTag(fyrOwnQuota)})` : ""}.`
      : ""
  }`;

  return (
    <div class={`ug${u.loading ? " busy" : ""}`}>
      <QuotasGroup accounts={accounts} multiHost={multiHost} now={now} filter={filter} onPickAccount={pickAccount} />
      {toolbar(hasCalib, activeMode)}

      <Group
        title="Overview"
        foot={`Every kind of token added up, subagents and the CLI's own calls included.${d.failed.length ? ` Not read: ${d.failed.join(", ")}.` : ""}`}
        how="Raw tokens add every kind equally; Est. quota weights them by approximate quota cost (input 1×, output 5×, cache write 1.25×/2×, cache read 0.1×, plus model tier) and scales against each account's calibrated quota readings."
      >
        <div class="ug-kpis">
          <div class="ug-kpi">
            <span class="ug-kl">Total tokens</span>
            <b class="ug-kv">{tokens(total.total)}</b>
            <span class="ug-ks">
              {total.reports.toLocaleString()} {total.reports === 1 ? "turn" : "turns"}
              {range !== "today" && total.total > 0 ? ` · ${tokens(total.total / daysCount)}/d` : ""}
            </span>
          </div>
          {qPrimary && (
            <div class="ug-kpi" title={quotaTooltip(totalQuota)}>
              <span class="ug-kl">Est. quota</span>
              <b class="ug-kv">{formatQuotaTag(qPrimary)}</b>
              <span class="ug-ks">
                {qSecondary ? formatQuotaTag(qSecondary) : "weighted est."}
                {qPrimary.pooled ? " · pooled" : ""}
              </span>
            </div>
          )}
          <div class="ug-kpi">
            <span class="ug-kl">Output</span>
            <b class="ug-kv">{tokens(total.output)}</b>
            <span class="ug-ks">
              in {tokens(total.input)}
              {total.thinking > 0 ? ` · think ${tokens(total.thinking)}` : ""}
            </span>
          </div>
          <div class="ug-kpi">
            <span class="ug-kl">Cache hit</span>
            <b class="ug-kv">{hitRate !== null ? `${Math.round(hitRate * 10) / 10}%` : "—"}</b>
            <span class="ug-ks">
              read {tokens(total.cacheRead)} · write {tokens(total.cacheWrite5m + total.cacheWrite1h)}
            </span>
          </div>
        </div>

        <TokenMix total={total} mode={activeMode} />

        {buckets.length > 0 && (
          <div class="ug-act">
            <div class="ug-acth">
              <span class="ug-actl">{inspected ? (range === "today" ? `Hour ${inspected.at}` : inspected.at) : range === "today" ? "Today by hour" : "Daily activity"}</span>
              {shownBucket && (
                <span class="ug-actv">
                  {!inspected && <span class="ug-actp">peak {shownBucket.tick} · </span>}
                  {tokens(shownBucket.total)}
                  {shownBucketEst ? ` (${formatQuotaTag(shownBucketEst)})` : ""}
                  {inspected && shownBucket.reports ? ` · ${shownBucket.reports} turns` : ""}
                </span>
              )}
            </div>
            <UsageBars
              bars={bars}
              ticks={ticks}
              active={activeBar}
              onPick={setActiveBar}
              label={range === "today" ? "Tokens per hour today" : `Tokens per day, ${u.days[0]} to ${u.days[u.days.length - 1]}`}
            />
          </div>
        )}
      </Group>

      <Group title="Breakdown">
        <div class="ug-pills" role="tablist" aria-label="Group by">
          {availableQuickBys.map((k) => (
            <button
              key={k}
              type="button"
              role="tab"
              aria-selected={by === k}
              class={`ug-pill${by === k ? " on" : ""}`}
              onClick={() => setBy(k)}
            >
              {byLabel(k)}
            </button>
          ))}
          {availableMoreBys.length > 0 && (
            <select
              class={`ug-by${isMoreBy ? " on" : ""}`}
              aria-label="More groupings"
              value={isMoreBy ? by : ""}
              onChange={(e) => {
                const v = (e.target as HTMLSelectElement).value as UsageBy | "";
                if (v) setBy(v);
              }}
            >
              <option value="" disabled>
                More…
              </option>
              {availableMoreBys.map((k) => (
                <option key={k} value={k}>
                  {byLabel(k)}
                </option>
              ))}
            </select>
          )}
        </div>
        <Rows
          rows={mergeUsage(d.by, by, linkOf)}
          empty="No tokens counted in this range."
          mode={activeMode}
          range={range}
          calib={calib}
          pick={pick(by)}
          action={by === "thread" ? "open the thread" : "show only this"}
        />
      </Group>

      <OverheadGroup
        hosts={d.overhead}
        total={total.total}
        totalWeighted={total.weighted}
        totalQuota={qPrimary}
        avgModelWeight={avgModelWeight}
      />

      <Group title="Fyr's own calls" foot={fyrFoot}>
        <Rows
          rows={fyr}
          empty="Fyr made no calls of its own in this range."
          mode={activeMode}
          range={range}
          calib={calib}
          pick={filter?.key === "source" ? undefined : pick("source")}
          action="show only this"
        />
      </Group>
    </div>
  );
}

/** V0.usage-overhead, V0.usage-quota: Fyr's overhead inside the agents' turns, by part, with both raw token share and
 *  estimated quota share (since most overhead is cheap cache reads). */
function OverheadGroup({
  hosts,
  total,
  totalWeighted,
  totalQuota,
  avgModelWeight,
}: {
  hosts: HostOverhead[];
  total: number;
  totalWeighted: number;
  totalQuota?: { name: string; pct: number };
  avgModelWeight: number;
}) {
  const { lines, uncalibrated } = mergeOverhead(hosts);
  const sum = lines.reduce((n, l) => n + l.total, 0);
  const sumW = lines.reduce((n, l) => n + overheadWeighted(l, avgModelWeight), 0);
  if (!hosts.length) return null;
  const pct = (n: number, denom: number) => (denom > 0 ? `${Math.round((n / denom) * 1000) / 10}%` : "0%");
  const ovQuotaPct = totalQuota && totalWeighted > 0 ? (sumW / totalWeighted) * totalQuota.pct : 0;
  return (
    <Group
      title="Fyr's overhead in agent turns"
      foot={`Inside the turns' tokens above, not on top of them: ${pct(sum, total)} of tokens${
        totalWeighted > 0 ? ` (est. ${pct(sumW, totalWeighted)} of quota weight${totalQuota && ovQuotaPct > 0 ? `, ${formatQuotaTag({ name: totalQuota.name, pct: ovQuotaPct })}` : ""})` : ""
      }${uncalibrated ? ` · ${uncalibrated.toLocaleString()} requests still calibrating` : ""}.`}
    >
      {lines.map((l) => {
        const lw = overheadWeighted(l, avgModelWeight);
        const lq = totalQuota && totalWeighted > 0 ? (lw / totalWeighted) * totalQuota.pct : 0;
        const sub = totalQuota && lq > 0 ? formatQuotaTag({ name: totalQuota.name, pct: lq }) : totalWeighted > 0 ? `${pct(lw, totalWeighted)} wt` : pct(l.total, total);
        return (
          <Row
            key={l.id}
            class="ug-r ug-ov"
            title={l.label}
            desc={`${l.desc}. ${overheadKinds(l)}`}
            end={
              <span class="ug-end" title={`${l.total.toLocaleString()} tokens (${pct(l.total, total)} of tokens, est. ${pct(lw, totalWeighted)} of quota weight)`}>
                <b class="ug-n">{tokens(l.total)}</b>
                <span class="ug-sub">{sub}</span>
              </span>
            }
          />
        );
      })}
    </Group>
  );
}

// Decision 0046, V0.provider-pick: pure, synchronous PickProvider for New thread
// pre-selection. Mirrors internal/engine/provider_pick.go (pinned by parity fixture).
import { untilLabel } from "./format.ts";
import type { Quota } from "./quota.ts";
import type { Profile, Project, ProviderEntry, ProviderPolicy } from "./types.ts";

const SESSION_STALE_MS = 6 * 60 * 60 * 1000;
const RECENT_END_MS = 10 * 60 * 1000;
const NEUTRAL_PRESSURE = 50;
const HOT_THRESHOLD = 85;
const HOT_PENALTY = 25;
const LOAD_WEIGHT = 15;
const OUT_COOL_LIMIT = 95;

type QuotaWindow = NonNullable<Quota["windows"]>[number];

export interface PickThread {
  id: string;
  profile: string;
  running: boolean;
  starting?: string | null;
  handover?: { to: string; model?: string; at: string } | null;
  runEndedAt?: string | null;
  archivedAt?: string | null;
}

export interface PickInput {
  policy: ProviderPolicy;
  project?: Pick<Project, "id" | "rid" | "name" | "groupId">;
  profiles: readonly Profile[];
  quotas: readonly Quota[];
  threads: readonly PickThread[];
  now: number;
  /** Optional clock formatter (used for deterministic UTC parity tests; defaults to untilLabel). */
  formatClock?: (iso: string, now: number) => string;
}

export interface PickResult {
  found: boolean;
  entry: ProviderEntry;
  resolvedModel: string;
  reason: string;
}

const WINDOW_RE = /^\d+\s*(?:h|d|w|mo)(?:\s+(.+))?$/i;
const OPENAI_RE = /(?:^|[-/])o[134](?:$|-)/;

function parseTime(iso: string | null | undefined): number | undefined {
  if (!iso) return undefined;
  const ms = Date.parse(iso);
  return Number.isNaN(ms) ? undefined : ms;
}

function hasWord(s: string, word: string): boolean {
  return s.split(/[^a-z0-9]+/).includes(word);
}

/** Classify a quota window name's model scope, or "" for unscoped/non-model windows. */
function modelScopeKind(windowName: string): string {
  const m = WINDOW_RE.exec(windowName.trim());
  const raw = m?.[1]?.trim();
  if (!raw) return "";
  const sc = raw.toLowerCase();
  if (sc.includes("gemini")) return "gemini";
  if (sc.includes("claude") || sc.includes("gpt") || sc === "3p") return "claude-gpt";
  if (sc === "opus" || hasWord(sc, "opus")) return "opus";
  if (sc === "sonnet" || hasWord(sc, "sonnet")) return "sonnet";
  if (sc === "haiku" || hasWord(sc, "haiku")) return "haiku";
  return "";
}

function windowMatchesModel(windowName: string, resolvedModel: string): boolean {
  const kind = modelScopeKind(windowName);
  if (!kind) return true;
  const m = resolvedModel.trim().toLowerCase();
  if (!m) return true;
  if (kind === "gemini" || kind === "claude-gpt") {
    if (m.includes("gemini")) return kind === "gemini";
    if (m.includes("claude") || m.includes("opus") || m.includes("sonnet") || m.includes("haiku") || m.includes("gpt") || m.includes("openai") || OPENAI_RE.test(m)) {
      return kind === "claude-gpt";
    }
    return true;
  }
  if (kind === "opus" || kind === "sonnet" || kind === "haiku") {
    if (m.includes("opus")) return kind === "opus";
    if (m.includes("sonnet")) return kind === "sonnet";
    if (m.includes("haiku")) return kind === "haiku";
    return true;
  }
  return true;
}

function nonExpiredWindows(q: Quota | undefined, now: number): QuotaWindow[] {
  if (!q?.windows?.length) return [];
  const updatedMs = parseTime(q.updatedAt);
  const out: QuotaWindow[] = [];
  for (const w of q.windows) {
    const resetMs = parseTime(w.resetsAt);
    if (resetMs !== undefined && resetMs <= now) continue;
    if (q.source === "session" && resetMs === undefined && updatedMs !== undefined && now - updatedMs > SESSION_STALE_MS) continue;
    out.push(w);
  }
  return out;
}

/** Non-expired quota windows on `q` that apply to `resolvedModel` at `now` (decision 0046 §3.1). */
export function applicableWindows(q: Quota | undefined, resolvedModel: string, now: number): QuotaWindow[] {
  return nonExpiredWindows(q, now).filter((w) => windowMatchesModel(w.name, resolvedModel));
}

function resolveEntryModel(entry: ProviderEntry, prof: Profile): string {
  if (entry.model && (!prof.models.length || prof.models.includes(entry.model))) {
    return entry.model;
  }
  return prof.defaultModel ?? prof.models[0] ?? "";
}

function allowedProvider(p: Profile, project: Pick<Project, "id" | "rid" | "groupId"> | undefined, policy: ProviderPolicy): boolean {
  const pid = project?.rid ?? project?.id;
  const gid = project?.groupId;
  if (p.projects?.length || p.groups?.length) {
    if (!project) return false;
    const inProject = !!pid && !!p.projects?.includes(pid);
    const inGroup = !!gid && !!p.groups?.includes(gid);
    if (!inProject && !inGroup) return false;
  }
  if (policy.strict) {
    const inPrimary = (policy.primary ?? []).some((e) => e.profile === p.id);
    const inFallback = (policy.fallback ?? []).some((e) => e.profile === p.id);
    if (!inPrimary && !inFallback) return false;
  }
  return true;
}

interface EvaluatedEntry {
  index: number;
  entry: ProviderEntry;
  profName: string;
  authKind: string;
  resolvedModel: string;
  eligible: boolean;
  skipWhy: string;
  pressureKnown: boolean;
  pressure: number;
  load: number;
  score: number;
}

function entryLabel(c: EvaluatedEntry, disambiguateModel: boolean): string {
  const name = c.profName || c.entry.profile;
  return disambiguateModel && c.resolvedModel ? `${name} (${c.resolvedModel})` : name;
}

function loadText(n: number): string {
  return n <= 0 ? "idle" : `${n} active`;
}

function ineligibleSentence(label: string, skipWhy: string): string {
  if (skipWhy.startsWith("out of quota") || skipWhy.startsWith("not on this host") || skipWhy.startsWith("not allowed") || skipWhy === "at 100%") {
    return `${label} is ${skipWhy}`;
  }
  if (skipWhy === "no balance left") return `${label} has no balance left`;
  return `${label} cannot run (${skipWhy})`;
}

/** Pure, synchronous provider selection for a new thread under `policy` (decision 0046 §3). */
export function pickProvider(input: PickInput): PickResult {
  const fmtClock = input.formatClock ?? untilLabel;
  const profById = new Map<string, Profile>();
  for (const p of input.profiles) profById.set(p.id, p);

  const quotaByProfile = new Map<string, Quota>();
  for (const q of input.quotas) quotaByProfile.set(q.profile, q);

  const accountOf = (profileId: string): string => quotaByProfile.get(profileId)?.account || profileId;

  const updatedByAccount = new Map<string, number>();
  for (const q of quotaByProfile.values()) {
    const upd = parseTime(q.updatedAt);
    if (upd === undefined) continue;
    const acct = accountOf(q.profile);
    const prev = updatedByAccount.get(acct);
    if (prev === undefined || upd > prev) updatedByAccount.set(acct, upd);
  }

  // Decision 0046 §3.3: count distinct non-archived threads per account where
  // (running || starting != null || handover != null) or (runEndedAt > q.updatedAt && now - runEndedAt <= 10m).
  const loadByAccount = new Map<string, number>();
  const seenThreads = new Set<string>();
  for (const th of input.threads) {
    if (th.archivedAt || !th.profile) continue;
    if (th.id) {
      if (seenThreads.has(th.id)) continue;
      seenThreads.add(th.id);
    }
    const acct = accountOf(th.profile);
    if (th.running || th.starting || th.handover) {
      loadByAccount.set(acct, (loadByAccount.get(acct) ?? 0) + 1);
      continue;
    }
    const endedMs = parseTime(th.runEndedAt);
    if (endedMs !== undefined) {
      const updMs = updatedByAccount.get(acct);
      const afterReading = updMs === undefined || endedMs > updMs;
      const recent = input.now - endedMs <= RECENT_END_MS;
      if (afterReading && recent) {
        loadByAccount.set(acct, (loadByAccount.get(acct) ?? 0) + 1);
      }
    }
  }

  const evalList = (entries: readonly ProviderEntry[]): EvaluatedEntry[] =>
    entries.map((entry, index): EvaluatedEntry => {
      const base: EvaluatedEntry = {
        index,
        entry,
        profName: "",
        authKind: "",
        resolvedModel: "",
        eligible: false,
        skipWhy: "",
        pressureKnown: false,
        pressure: NEUTRAL_PRESSURE,
        load: 0,
        score: NEUTRAL_PRESSURE,
      };
      const prof = profById.get(entry.profile);
      if (!prof) return { ...base, skipWhy: "not on this host" };
      const resolvedModel = resolveEntryModel(entry, prof);
      const withProf = { ...base, profName: prof.name, authKind: prof.authKind ?? "", resolvedModel };
      if (prof.unavailable) {
        return { ...withProf, skipWhy: prof.unavailable.trim().replace(/\.$/, "") };
      }
      if (!allowedProvider(prof, input.project, input.policy)) {
        return { ...withProf, skipWhy: "not allowed for this project" };
      }
      const q = quotaByProfile.get(entry.profile);
      const nonExp = nonExpiredWindows(q, input.now);
      const applicable: QuotaWindow[] = [];
      const otherScoped: QuotaWindow[] = [];
      for (const w of nonExp) {
        if (windowMatchesModel(w.name, resolvedModel)) applicable.push(w);
        else if (modelScopeKind(w.name)) otherScoped.push(w);
      }
      // Check applicable windows >= 100%.
      let exhausted = false;
      let exhaustResetIso: string | undefined;
      let exhaustResetMs: number | undefined;
      for (const w of applicable) {
        if (w.usedPct >= 100) {
          exhausted = true;
          const rMs = parseTime(w.resetsAt);
          if (rMs !== undefined && (exhaustResetMs === undefined || rMs > exhaustResetMs)) {
            exhaustResetMs = rMs;
            exhaustResetIso = w.resetsAt;
          }
        }
      }
      if (exhausted) {
        return { ...withProf, skipWhy: exhaustResetIso ? `out of quota until ${fmtClock(exhaustResetIso, input.now)}` : "at 100%" };
      }
      // Check api-key balance > 0.
      if (prof.authKind === "api-key" && q?.balance?.amount !== undefined && q.balance.amount <= 0) {
        return { ...withProf, skipWhy: "no balance left" };
      }
      // Model-bucket-aware OutUntil (decision 0046 §3.2).
      const outMs = parseTime(q?.outUntil);
      if (q?.outUntil && outMs !== undefined && outMs > input.now) {
        const otherExhausted = otherScoped.some((w) => w.usedPct >= 100);
        const allApplicableCool = applicable.length > 0 && applicable.every((w) => w.usedPct < OUT_COOL_LIMIT);
        if (!(otherExhausted && allApplicableCool)) {
          return { ...withProf, skipWhy: `out of quota until ${fmtClock(q.outUntil, input.now)}` };
        }
      }
      const pressureKnown = applicable.length > 0;
      const pressure = pressureKnown ? Math.max(...applicable.map((w) => w.usedPct)) : NEUTRAL_PRESSURE;
      const load = loadByAccount.get(accountOf(entry.profile)) ?? 0;
      const hotPenalty = pressureKnown && pressure >= HOT_THRESHOLD ? HOT_PENALTY : 0;
      const score = pressure + hotPenalty + LOAD_WEIGHT * load;
      return { ...withProf, eligible: true, pressureKnown, pressure, load, score };
    });

  const evalPrimary = evalList(input.policy.primary ?? []);
  const subPrimary: EvaluatedEntry[] = [];
  const paidPrimary: EvaluatedEntry[] = [];
  for (const ev of evalPrimary) {
    if (!ev.eligible) continue;
    if (ev.authKind === "api-key") paidPrimary.push(ev);
    else subPrimary.push(ev);
  }
  const pool = subPrimary.length > 0 ? subPrimary : paidPrimary;
  if (pool.length > 0) {
    let best = pool[0];
    if (input.policy.pickMode === "balance") {
      for (let i = 1; i < pool.length; i++) {
        if (pool[i].score < best.score) best = pool[i];
      }
    } else {
      const cool = pool.find((c) => !(c.pressureKnown && c.pressure >= HOT_THRESHOLD));
      if (cool) best = cool;
    }
    let reason = "";
    if (best.index !== 0 && evalPrimary.length > 0) {
      const first = evalPrimary[0];
      const sameProf = first.entry.profile === best.entry.profile && first.resolvedModel !== best.resolvedModel;
      const firstLabel = entryLabel(first, sameProf);
      const bestLabel = entryLabel(best, sameProf);
      if (!first.eligible) {
        reason = `Skipped ${firstLabel} (${first.skipWhy})`;
      } else if (first.authKind === "api-key" && best.authKind !== "api-key") {
        reason = `Preferred subscription ${bestLabel} over pay-per-token ${firstLabel}`;
      } else if (input.policy.pickMode !== "balance") {
        reason = `Skipped ${firstLabel} (${Math.round(first.pressure)}% used)`;
      } else if (best.pressureKnown && first.pressureKnown && Math.round(best.pressure) < Math.round(first.pressure)) {
        reason = `Balanced to ${bestLabel} · ${Math.round(best.pressure)}% vs ${Math.round(first.pressure)}% on ${firstLabel}`;
      } else if (best.load < first.load) {
        reason = `Balanced to ${bestLabel} · ${loadText(best.load)} vs ${loadText(first.load)} on ${firstLabel}`;
      } else if (best.pressureKnown && !first.pressureKnown) {
        reason = `Balanced to ${bestLabel} · ${Math.round(best.pressure)}% vs unknown on ${firstLabel}`;
      } else if (!best.pressureKnown && first.pressureKnown) {
        reason = `Balanced to ${bestLabel} · unknown vs ${Math.round(first.pressure)}% on ${firstLabel}`;
      } else {
        reason = `Balanced to ${bestLabel}`;
      }
    }
    return { found: true, entry: best.entry, resolvedModel: best.resolvedModel, reason };
  }

  const evalFallback = evalList(input.policy.fallback ?? []);
  for (const cand of evalFallback) {
    if (!cand.eligible) continue;
    let reason = "";
    if (evalPrimary.length > 0) {
      const first = evalPrimary[0];
      const sameProf = first.entry.profile === cand.entry.profile && first.resolvedModel !== cand.resolvedModel;
      reason = `Skipped ${entryLabel(first, sameProf)} (${first.skipWhy})`;
    } else if (cand.index > 0) {
      const first = evalFallback[0];
      const sameProf = first.entry.profile === cand.entry.profile && first.resolvedModel !== cand.resolvedModel;
      reason = `Skipped ${entryLabel(first, sameProf)} (${first.skipWhy})`;
    }
    return { found: true, entry: cand.entry, resolvedModel: cand.resolvedModel, reason };
  }

  let reason = "";
  if (evalPrimary.length > 0) reason = ineligibleSentence(entryLabel(evalPrimary[0], false), evalPrimary[0].skipWhy);
  else if (evalFallback.length > 0) reason = ineligibleSentence(entryLabel(evalFallback[0], false), evalFallback[0].skipWhy);
  return { found: false, entry: { profile: "" }, resolvedModel: "", reason };
}

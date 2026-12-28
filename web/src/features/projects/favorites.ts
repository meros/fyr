// V0.thread-favorites: learned favorites for project + provider/model combinations in New thread, derived from
// recent and frequent owner-started threads across online hosts using exponential time-decay frecency. Pure.

import type { HostId } from "../../state/hostid.ts";
import { multiHost } from "../hosts/hosts.ts";
import { modelName } from "../providers/model-choice.ts";
import {
  chooseHost,
  chooseProject,
  forProject,
  formHost,
  groupFor,
  pickModel,
  setWorkspaceProjects,
  workspaceProjectIds,
  type FormCtx,
  type NewThreadForm,
  type Remembered,
} from "../new-thread/new-thread.ts";
import { memberOn, projectOf, recordOf } from "./projects.ts";
import { effortsFor, startEffort } from "../providers/providers.ts";
import type { Profile, Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { rowHost } from "./usual.ts";

/** Default maximum number of favorite chips shown in New thread. */
export const FAVORITES_LIMIT = 5;

/** Frecency half-life in days: a thread started 14 days ago weighs half as much as one started now. */
export const FAVORITES_HALF_LIFE_DAYS = 14;

const DAY_MS = 86_400_000;
const KEY_SEP = "\u0000";

export interface FavoriteCombo {
  /** Stable unique key for React/Preact keying: `${host}\0${projectId ?? ""}\0${profile}\0${model}` */
  key: string;
  host: HostId;
  hostName?: string;
  /** The project record on `host`, or undefined for "No project". */
  project?: Project;
  projectId?: string;
  /** V0.workspace-ux: ordered project IDs for a learned multi-project workspace combo. */
  projectIds?: string[];
  projectName: string;
  profile: string;
  profileName: string;
  profileColor?: string;
  model: string;
  modelLabel: string;
  /** True when the chip should name the provider alongside the model (e.g. two providers share the model name, or default model). */
  showProfile: boolean;
  /** Highest-scoring valid effort for this combo ("" leaves effort to the model/provider default). */
  effort: string;
  /** True when `effort` is explicit and differs from the provider's default effort. */
  showEffort: boolean;
  /** True when multi-host and `host` is not the owner's first (default) host. */
  showHost: boolean;
  /** Exponentially decayed frecency score. */
  score: number;
  /** Number of qualifying threads in this combo. */
  count: number;
  /** Timestamp (ms) of the most recent qualifying thread. */
  lastAt: number;
}

export interface LearnOptions {
  limit?: number;
  halfLifeDays?: number;
}

function resolveThreadProject(
  t: Pick<Thread, "projectId" | "project">,
  host: HostId,
  ctx: FormCtx,
  isMulti: boolean,
): { kind: "project"; project: Project } | { kind: "none" } | { kind: "skip" } {
  if (!t.projectId && !t.project) return { kind: "none" };
  if (t.projectId) {
    const rec = recordOf(ctx.projects, t.projectId);
    if (rec && (!isMulti || !rec.hostId || rec.hostId === host)) {
      return { kind: "project", project: rec };
    }
  }
  const found = projectOf(t, ctx.projects);
  if (found) {
    if (isMulti) {
      const m = memberOn(found, host);
      if (m) return { kind: "project", project: m };
    } else {
      return { kind: "project", project: found };
    }
  }
  // Named project is archived, deleted, or currently hidden (quiet hours): never downgrade it to "No project".
  return { kind: "skip" };
}

/** Label count map per host, to detect when two available providers share a readable model name. */
function ambiguousModelsByHost(profiles: FormCtx["profiles"], hosts: Set<HostId>): Map<HostId, Set<string>> {
  const out = new Map<HostId, Set<string>>();
  for (const h of hosts) {
    const ps = (profiles[h] ?? []).filter((p) => !p.unavailable);
    const seen = new Map<string, number>();
    for (const p of ps) {
      const names = new Set((p.models.length ? p.models : [""]).map((m) => (m ? modelName(p, m) : "default")));
      for (const nm of names) seen.set(nm, (seen.get(nm) ?? 0) + 1);
    }
    const dup = new Set<string>();
    for (const [nm, n] of seen) if (n > 1) dup.add(nm);
    out.set(h, dup);
  }
  return out;
}

interface Bucket {
  key: string;
  host: HostId;
  hostName?: string;
  project?: Project;
  profile: Profile;
  model: string;
  score: number;
  count: number;
  lastAt: number;
  efforts: Map<string, number>;
}

/**
 * Learn top project + provider/model combinations from recent and frequently started threads.
 * Excludes agent-spawned (`parent`) and handover-created (`handedOverFrom`) threads, offline hosts,
 * archived/quiet/unknown projects, unavailable or policy-disallowed providers, and disabled/off models.
 */
export function learnFavorites(ctx: FormCtx, opts: LearnOptions = {}): FavoriteCombo[] {
  const limit = opts.limit ?? FAVORITES_LIMIT;
  if (limit <= 0) return [];
  const halfLifeMs = Math.max(1, opts.halfLifeDays ?? FAVORITES_HALF_LIFE_DAYS) * DAY_MS;
  const now = ctx.now ?? Date.now();
  const isMulti = multiHost(ctx.hosts);

  const onlineHosts = new Set<HostId>();
  const hostNames = new Map<HostId, string>();
  if (ctx.hosts?.length) {
    for (const h of ctx.hosts) {
      if (h.id && h.online !== false) {
        onlineHosts.add(h.id);
        hostNames.set(h.id, h.name);
      }
    }
  } else {
    for (const h of Object.keys(ctx.profiles) as HostId[]) onlineHosts.add(h);
  }
  if (!onlineHosts.size) return [];

  const threads = ctx.threads ?? [];
  const buckets = new Map<string, Bucket>();

  for (const t of threads) {
    if (t.parent || t.handedOverFrom) continue;
    if (!t.profile) continue;
    const host = t.hostId;
    if (!host || !onlineHosts.has(host)) continue;

    const resolved = resolveThreadProject(t, host, ctx, isMulti);
    if (resolved.kind === "skip") continue;
    const project = resolved.kind === "project" ? resolved.project : undefined;

    const hostPs = ctx.profiles[host] ?? [];
    if (!hostPs.length) continue;
    const { group, gp } = groupFor(ctx, project, host);
    const allowed = forProject(hostPs, project, group, gp);
    const prof = allowed.find((p) => p.id === t.profile && !p.unavailable);
    if (!prof) continue;

    let model = "";
    if (prof.models.length > 0) {
      if (t.model) {
        if (!prof.models.includes(t.model)) continue; // skip disabled/retired models
        model = t.model;
      } else {
        model = prof.defaultModel ?? prof.models[0] ?? "";
      }
    }

    const at = Date.parse(t.createdAt) || Date.parse(t.updatedAt) || 0;
    const weight = at > 0 ? Math.pow(2, -Math.max(0, now - at) / halfLifeMs) : 0.25;

    const validEfforts = effortsFor(prof, model);
    const eff = t.effort && validEfforts.includes(t.effort) ? t.effort : "";

    const key = `${host}${KEY_SEP}${project?.id ?? ""}${KEY_SEP}${prof.id}${KEY_SEP}${model}`;
    let b = buckets.get(key);
    if (!b) {
      b = {
        key,
        host,
        hostName: hostNames.get(host),
        project,
        profile: prof,
        model,
        score: 0,
        count: 0,
        lastAt: 0,
        efforts: new Map(),
      };
      buckets.set(key, b);
    }
    b.score += weight;
    b.count += 1;
    if (at > b.lastAt) b.lastAt = at;
    b.efforts.set(eff, (b.efforts.get(eff) ?? 0) + weight);
  }

  // V0.workspace-ux: learn multi-project workspace combinations into the single Favorites strip.
  const wsBuckets = new Map<string, { host: HostId; hostName?: string; projects: Project[]; ids: string[]; score: number; count: number; lastAt: number }>();
  for (const g of ctx.goals ?? []) {
    if (g.projects.length < 2 || !onlineHosts.has(g.hostId)) continue;
    const resolved: Project[] = [];
    for (const pid of g.projects) {
      const rec = recordOf(ctx.projects, pid);
      if (rec && (!isMulti || !rec.hostId || rec.hostId === g.hostId)) resolved.push(rec);
    }
    if (resolved.length < 2) continue;
    const ids = resolved.map((p) => p.id!);
    const key = `ws${KEY_SEP}${g.hostId}${KEY_SEP}${ids.join(",")}`;
    const at = Date.parse(g.activityAt || g.updatedAt || g.createdAt) || 0;
    const weight = at > 0 ? Math.pow(2, -Math.max(0, now - at) / halfLifeMs) : 0.25;
    let b = wsBuckets.get(key);
    if (!b) {
      b = { host: g.hostId, hostName: hostNames.get(g.hostId), projects: resolved, ids, score: 0, count: 0, lastAt: 0 };
      wsBuckets.set(key, b);
    }
    b.score += weight;
    b.count += 1;
    if (at > b.lastAt) b.lastAt = at;
  }

  if (!buckets.size && !wsBuckets.size) return [];

  const ambiguous = ambiguousModelsByHost(ctx.profiles, onlineHosts);

  const list: FavoriteCombo[] = [];
  for (const b of wsBuckets.values()) {
    const showHost = !!rowHost({ host: b.hostName, hostId: b.host }, ctx.hosts);
    list.push({
      key: `ws${KEY_SEP}${b.host}${KEY_SEP}${b.ids.join(",")}`,
      host: b.host,
      hostName: b.hostName,
      project: b.projects[0],
      projectId: b.ids[0],
      projectIds: b.ids,
      projectName: b.projects.map((p) => p.name).join(" · "),
      profile: "",
      profileName: "Workspace",
      model: "",
      modelLabel: "Workspace",
      showProfile: false,
      effort: "",
      showEffort: false,
      showHost,
      score: b.score,
      count: b.count,
      lastAt: b.lastAt,
    });
  }
  for (const b of buckets.values()) {
    let bestEffort = "";
    let bestEffortScore = -1;
    for (const [e, s] of b.efforts) {
      if (s > bestEffortScore || (s === bestEffortScore && e === "")) {
        bestEffort = e;
        bestEffortScore = s;
      }
    }
    const modelLabel = b.model ? modelName(b.profile, b.model) : "default";
    const dupSet = ambiguous.get(b.host);
    const showProfile = !b.model || !!dupSet?.has(modelLabel);
    const showEffort = !!bestEffort && bestEffort !== (b.profile.defaultEffort ?? "");
    const showHost = !!rowHost({ host: b.hostName, hostId: b.host }, ctx.hosts);
    list.push({
      key: b.key,
      host: b.host,
      hostName: b.hostName,
      project: b.project,
      projectId: b.project?.id,
      projectName: b.project?.name ?? "No project",
      profile: b.profile.id,
      profileName: b.profile.name,
      profileColor: b.profile.color || undefined,
      model: b.model,
      modelLabel,
      showProfile,
      effort: bestEffort,
      showEffort,
      showHost,
      score: b.score,
      count: b.count,
      lastAt: b.lastAt,
    });
  }

  list.sort((a, b) => {
    if (Math.abs(b.score - a.score) > 1e-9) return b.score - a.score;
    if (b.lastAt !== a.lastAt) return b.lastAt - a.lastAt;
    const pCmp = a.projectName.localeCompare(b.projectName);
    if (pCmp !== 0) return pCmp;
    const mCmp = a.modelLabel.localeCompare(b.modelLabel);
    if (mCmp !== 0) return mCmp;
    return a.profileName.localeCompare(b.profileName);
  });

  return list.slice(0, limit);
}

/** True when the form's current host, project(s), provider, model, and effort match `fav`. */
export function matchesFavorite(f: NewThreadForm, ctx: FormCtx, fav: FavoriteCombo): boolean {
  if (f.creating !== null) return false;
  if (formHost(f, ctx) !== fav.host) return false;
  if (fav.projectIds?.length) {
    if (!f.goal) return false;
    const cur = workspaceProjectIds(f);
    return cur.length === fav.projectIds.length && cur.every((id, i) => id === fav.projectIds![i]);
  }
  const curPid = f.projectId ?? undefined;
  if (curPid !== fav.projectId) return false;
  if (f.profile !== fav.profile || f.model !== fav.model) return false;
  const prof = (ctx.profiles[fav.host] ?? []).find((p) => p.id === fav.profile);
  const curEff = startEffort(prof, f.model, f.effortPick);
  const favEff = startEffort(prof, fav.model, fav.effort);
  return curEff === favEff;
}

/**
 * Favorites to display in New thread: hidden when empty, or when there is only a single learned
 * combination that already matches the form's initial selection (avoids redundant noise).
 */
export function visibleFavorites(list: FavoriteCombo[], initial: NewThreadForm, ctx: FormCtx): FavoriteCombo[] {
  if (list.length === 0) return [];
  if (list.length === 1 && matchesFavorite(initial, ctx, list[0])) return [];
  return list;
}

/**
 * Apply a favorite combination to the New thread form in one gesture: switches host if needed,
 * selects the project, applies the favorite's exact provider/model/effort (overriding project
 * defaults), and marks the picks as manual so arriving quotas never overwrite them.
 * Never touches typed text, title, or liveView.
 */
export function applyFavorite(f: NewThreadForm, fav: FavoriteCombo, ctx: FormCtx, last: Remembered = {}): NewThreadForm {
  const fromHost = formHost(f, ctx);
  const hostChanged = fav.host !== fromHost;
  let next = hostChanged ? { ...chooseHost(f, fav.host, ctx, last), reset: "" } : f;
  if (fav.projectIds?.length) {
    next = setWorkspaceProjects({ ...next, goal: true }, fav.projectIds, ctx, last);
    return {
      ...next,
      hand: {
        ...next.hand,
        ...(hostChanged ? { host: true } : {}),
        project: true,
      },
    };
  }
  next = chooseProject(next, fav.project ?? null, ctx, last);
  next = { ...pickModel(next, fav.profile, fav.model), effortPick: fav.effort };
  return {
    ...next,
    hand: {
      ...next.hand,
      ...(hostChanged ? { host: true } : {}),
      project: true,
      agent: true,
    },
  };
}

function relativeAge(at: number, now: number): string {
  if (at <= 0) return "";
  const mins = Math.max(0, Math.floor((now - at) / 60_000));
  if (mins < 2) return "just now";
  if (mins < 60) return `${mins}m ago`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs}h ago`;
  const days = Math.floor(hrs / 24);
  if (days < 14) return `${days}d ago`;
  const weeks = Math.floor(days / 7);
  if (weeks < 8) return `${weeks}w ago`;
  return `${Math.floor(days / 30)}mo ago`;
}

/** Accessible full description and tooltip for a favorite chip. */
export function favoriteTitle(fav: FavoriteCombo, now: number): string {
  const parts = fav.projectIds?.length ? [fav.projectName, "Workspace"] : [fav.projectName, fav.profileName];
  if (!fav.projectIds?.length && fav.model) parts.push(fav.modelLabel);
  if (fav.effort) parts.push(fav.effort);
  if (fav.showHost && fav.hostName) parts.push(`on ${fav.hostName}`);
  const uses = fav.projectIds?.length ? (fav.count === 1 ? "1 workspace" : `${fav.count} workspaces`) : fav.count === 1 ? "1 thread" : `${fav.count} threads`;
  const age = relativeAge(fav.lastAt, now);
  parts.push(age ? `${uses}, last ${age}` : uses);
  return parts.join(" · ");
}

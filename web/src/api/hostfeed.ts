// Decision 0031: the front's state (/api/front/state: the hosts) and each host's own state (/api/h/<id>/state) make the
// snapshot the store reads: one state per host, by install id (slice 2b). A record's host is the host whose state or
// frame it came in: it is stamped here, by name for what is shown (`host`) and by install id for what is sent
// (`hostId`). Pure.
import { decodeLock, type LockState } from "../features/hosts/unlock.ts";
import type { HostInfo } from "../features/hosts/hosts.ts";
import { decodeHosts } from "../features/hosts/hosts.ts";
import { bare, ref, unrefDeep, type HostId } from "../state/hostid.ts";
export { bare, ref, unrefDeep };
import type { DeployProgress } from "../features/hosts/deploy.ts";
import type { HostLoad, Slots } from "../features/hosts/host-load.ts";
import type { FyrEvent } from "../state/types/events.ts";
import type { Project, ProjectGroup } from "../state/types/project.ts";
import type { StateDTO } from "../state/types/state.ts";
import type { ThreadDTO } from "../state/types/thread.ts";
import { decodeProjectGroups } from "../features/projects/project-groups.ts";

/** /api/front/state: what belongs to no host. */
export interface FrontState {
  now: string;
  user: string;
  buildId?: string;
  front: { id: string; name: string };
  hosts: HostInfo[];
  projectOrder?: string[];
  hostMarks?: StateDTO["hostMarks"];
  /** Decision 0047: replicated project groups */
  projectGroups?: ProjectGroup[];
  /** V0.readonly-client: this device is read-only (it reads and changes its own view) */
  readOnly?: boolean;
  /** V0.passkey-unlock: this read-only device's unlock; V0.root-run: any device's Run as root keys */
  lock?: LockState;
}

/** The lock as the store keeps it: all of it for a read-only device; for a full one only its Run as root keys
 *  (V0.root-run), since a full device has no unlock. */
function lockOf(r: Record<string, unknown>): { lock?: LockState } {
  if (!r.lock || typeof r.lock !== "object") return {};
  const l = decodeLock(r.lock);
  if (r.readOnly === true) return { lock: l };
  return l.rootKeys?.length ? { lock: { rootKeys: l.rootKeys } } : {};
}

export function decodeFront(raw: unknown): FrontState {
  const r = (raw && typeof raw === "object" ? raw : {}) as Record<string, unknown>;
  const f = (r.front && typeof r.front === "object" ? r.front : {}) as Record<string, unknown>;
  const projectGroups = Array.isArray(r.projectGroups) ? decodeProjectGroups(r.projectGroups) : undefined;
  return {
    now: typeof r.now === "string" ? r.now : "",
    user: typeof r.user === "string" ? r.user : "",
    ...(typeof r.buildId === "string" ? { buildId: r.buildId } : {}),
    front: { id: typeof f.id === "string" ? f.id : "", name: typeof f.name === "string" ? f.name : "" },
    hosts: decodeHosts(r.hosts),
    ...(Array.isArray(r.projectOrder) ? { projectOrder: r.projectOrder.filter((x): x is string => typeof x === "string") } : {}),
    ...(r.hostMarks && typeof r.hostMarks === "object" ? { hostMarks: r.hostMarks as StateDTO["hostMarks"] } : {}),
    ...(projectGroups ? { projectGroups } : {}),
    ...(r.readOnly === true ? { readOnly: true } : {}),
    ...lockOf(r),
  };
}

/** The hosts that can be addressed: a host without an install id (a Fyr older than V0.124) is listed and has nothing. */
export function addressable(hosts: readonly HostInfo[]): (HostInfo & { id: HostId })[] {
  return hosts.filter((h): h is HostInfo & { id: HostId } => !!h.id);
}

// ---- refs (decision 0031 2.5) live in hostid.ts and are re-exported above ----

/** A thread as the client keeps it: its ref as its id (the host's in `rid`), its host's name and id, and the time the
 *  host went away while it is unreachable. */
export function stampThread(t: ThreadDTO, h: HostInfo & { id: HostId }): ThreadDTO {
  const { hostOffline: _, ...rest } = t;
  const host = h.id;
  return {
    ...rest,
    id: ref(host, t.id),
    rid: t.id,
    host: h.name,
    hostId: host,
    ...(t.projectId ? { projectId: ref(host, t.projectId) } : {}),
    ...(t.parent ? { parent: ref(host, t.parent) } : {}),
    ...(t.changes ? { changes: t.changes.map((c) => (c.threads ? { ...c, threads: c.threads.map((x) => ref(host, x)) } : c)) } : {}),
    ...(!h.online ? { hostOffline: h.since ?? new Date(0).toISOString() } : {}),
  };
}

export function stampProject(p: Project, h: HostInfo & { id: HostId }): Project {
  const host = h.id;
  return { ...p, ...(p.id ? { id: ref(host, p.id), rid: p.id } : {}), host: h.name, hostId: host };
}

/** A timeline event of a host's thread: its subject is the thread's ref. */
export function stampEvent(e: FyrEvent, host: HostId): FyrEvent {
  return { ...e, subject: ref(host, e.subject) };
}

/** A thread patch: the thread's ref, and the ids inside the patch as refs. */
export function stampPatch(p: { id: string; rev: number; base: number; patch: Record<string, unknown> }, host: HostId) {
  const patch = { ...p.patch };
  for (const k of ["projectId", "parent"]) if (typeof patch[k] === "string" && patch[k]) patch[k] = ref(host, patch[k] as string);
  return { ...p, id: ref(host, p.id), host, patch };
}

/** The ids a load or deploy names (a thread of that host; "self-deploy" is not one) as refs. */
export function stampSlots(x: Slots, host: HostId): Slots {
  const r = (id: string) => (id === "self-deploy" ? id : ref(host, id));
  const guard = x.guard
    ? {
        ...x.guard,
        events: x.guard.events ? x.guard.events.map((e) => (e.thread ? { ...e, thread: r(e.thread) } : e)) : x.guard.events,
        ...(x.guard.threads ? { threads: x.guard.threads.map((t) => ({ ...t, thread: r(t.thread) })) } : {}),
      }
    : undefined;
  return {
    ...x,
    held: (x.held ?? []).map((h) => ({ ...h, owner: r(h.owner) })),
    waiting: (x.waiting ?? []).map((h) => ({ ...h, owner: r(h.owner) })),
    ...(x.undeclared ? { undeclared: x.undeclared.map((u) => ({ ...u, thread: r(u.thread) })) } : {}),
    ...(guard ? { guard } : {}),
  };
}

export function stampLoad(l: HostLoad, host: HostId): HostLoad {
  const r = (id: string) => (id === "self-deploy" ? id : ref(host, id));
  const slots = (x: Slots) => stampSlots(x, host);
  const heavy = (l as { heavy?: Slots }).heavy;
  return {
    ...l,
    hostId: host,
    threads: (l.threads ?? []).map((t) => ({ ...t, id: r(t.id) })),
    ...(l.slots ? { slots: slots(l.slots) } : {}),
    ...(heavy ? ({ heavy: slots(heavy) } as object) : {}),
    ...(l.queue ? { queue: l.queue.map((e) => (e.priority ? e : { ...e, thread: r(e.thread) })) } : {}),
    ...(l.leftovers ? { leftovers: l.leftovers.map((x) => ({ ...x, thread: r(x.thread), ...(x.kept ? { kept: { ...x.kept, thread: r(x.kept.thread) } } : {}) })) } : {}),
    ...(l.temps ? { temps: l.temps.map((x) => (x.thread ? { ...x, thread: r(x.thread) } : x)) } : {}),
  };
}

/** Merge train members name threads of their host: stamp each member's thread id as a ref. Handles both the state's
 *  array and the stream's `{ trains }` wrapper. */
export function stampTrains(raw: unknown, host: HostId): unknown {
  const stampList = (list: unknown[]) =>
    list.map((x) => {
      if (!x || typeof x !== "object") return x;
      const r = x as Record<string, unknown>;
      if (!Array.isArray(r.members)) return x;
      return {
        ...r,
        members: r.members.map((m) => {
          if (!m || typeof m !== "object") return m;
          const mr = m as Record<string, unknown>;
          return typeof mr.thread === "string" && mr.thread ? { ...mr, thread: ref(host, mr.thread) } : m;
        }),
      };
    });
  if (Array.isArray(raw)) return stampList(raw);
  if (raw && typeof raw === "object" && Array.isArray((raw as { trains?: unknown }).trains)) {
    const o = raw as Record<string, unknown>;
    return { ...o, trains: stampList(o.trains as unknown[]) };
  }
  return raw;
}

/** V0.goals-client, V0.workspace-core, V0.workspace-deps-watch, V0.workspace-stacks-try-ship: a workspace/goal and every host-local ref it names, as refs. Takes the state's list and the stream's `{ goals }`. */
export function stampGoals(raw: unknown, host: HostId): unknown {
  const id = (v: unknown) => (typeof v === "string" && v ? ref(host, v) : v);
  const ids = (v: unknown) => (Array.isArray(v) ? v.map(id) : v);
  const list = (v: unknown, f: (o: Record<string, unknown>) => Record<string, unknown>) => (Array.isArray(v) ? v.map((x) => (x && typeof x === "object" ? f(x as Record<string, unknown>) : x)) : v);
  const refKeys = (v: unknown) => {
    if (!v || typeof v !== "object" || Array.isArray(v)) return v;
    const out: Record<string, unknown> = {};
    for (const [k, val] of Object.entries(v as Record<string, unknown>)) out[ref(host, k)] = val;
    return out;
  };
  const changeRef = (v: unknown) => (v && typeof v === "object" ? { ...(v as Record<string, unknown>), thread: id((v as Record<string, unknown>).thread) } : v);
  const liveSlot = (v: unknown) => {
    if (!v || typeof v !== "object") return v;
    const o = v as Record<string, unknown>;
    return { ...o, ...(o.stackId ? { stackId: id(o.stackId) } : {}), ...(o.heads ? { heads: refKeys(o.heads) } : {}) };
  };
  const tryRun = (v: unknown) => {
    if (!v || typeof v !== "object") return v;
    const o = v as Record<string, unknown>;
    return { ...o, ...(o.heads ? { heads: refKeys(o.heads) } : {}) };
  };
  const goals = (v: unknown) =>
    list(v, (g) => ({
      ...g,
      id: id(g.id),
      lead: id(g.lead),
      threads: ids(g.threads),
      projectId: id(g.projectId),
      ...(g.projects ? { projects: ids(g.projects) } : {}),
      ...(g.stackId ? { stackId: id(g.stackId) } : {}),
      ...(g.still ? { still: id(g.still) } : {}),
      ...(g.acts ? { acts: list(g.acts, (a) => ({ ...a, thread: id(a.thread) })) } : {}),
      ...(g.deps ? { deps: list(g.deps, (d) => ({ ...d, from: changeRef(d.from), after: changeRef(d.after) })) } : {}),
      ...(g.liveSlot ? { liveSlot: liveSlot(g.liveSlot) } : {}),
      ...(g.tryRun ? { tryRun: tryRun(g.tryRun) } : {}),
      points: list(g.points, (p) => ({
        ...p,
        open: id(p.open),
        threads: ids(p.threads),
        changes: list(p.changes, (c) => ({ ...c, thread: id(c.thread) })),
        ...(p.runs ? { runs: list(p.runs, (r) => ({ ...r, thread: id(r.thread) })) } : {}),
      })),
    }));
  if (Array.isArray(raw)) return goals(raw);
  return raw && typeof raw === "object" ? { ...raw, goals: goals((raw as { goals?: unknown }).goals) } : raw;
}

/** V0.workspace-stacks-try-ship: a host's stacks with id and projects[].projectId stamped as refs. */
export function stampStacks(raw: unknown, host: HostId): unknown {
  const id = (v: unknown) => (typeof v === "string" && v ? ref(host, v) : v);
  const stampList = (v: unknown) =>
    Array.isArray(v)
      ? v.map((x) => {
          if (!x || typeof x !== "object") return x;
          const s = x as Record<string, unknown>;
          return {
            ...s,
            id: id(s.id),
            ...(Array.isArray(s.projects)
              ? {
                  projects: s.projects.map((p) => {
                    if (!p || typeof p !== "object") return p;
                    const po = p as Record<string, unknown>;
                    return { ...po, projectId: id(po.projectId) };
                  }),
                }
              : {}),
          };
        })
      : v;
  if (Array.isArray(raw)) return stampList(raw);
  return raw && typeof raw === "object" ? { ...raw, stacks: stampList((raw as { stacks?: unknown }).stacks) } : raw;
}

/** V0.workspace-stacks-try-ship: a host's active live slots with stackId, workspaceId and heads keys stamped as refs. */
export function stampLiveSlots(raw: unknown, host: HostId): unknown {
  const id = (v: unknown) => (typeof v === "string" && v ? ref(host, v) : v);
  const refKeys = (v: unknown) => {
    if (!v || typeof v !== "object" || Array.isArray(v)) return v;
    const out: Record<string, unknown> = {};
    for (const [k, val] of Object.entries(v as Record<string, unknown>)) out[ref(host, k)] = val;
    return out;
  };
  const stampList = (v: unknown) =>
    Array.isArray(v)
      ? v.map((x) => {
          if (!x || typeof x !== "object") return x;
          const s = x as Record<string, unknown>;
          return {
            ...s,
            stackId: id(s.stackId),
            workspaceId: id(s.workspaceId),
            ...(s.heads ? { heads: refKeys(s.heads) } : {}),
          };
        })
      : v;
  if (Array.isArray(raw)) return stampList(raw);
  return raw && typeof raw === "object" ? { ...raw, liveSlots: stampList((raw as { liveSlots?: unknown }).liveSlots) } : raw;
}

export function stampDeploy(d: DeployProgress, host: HostId): DeployProgress {
  return { ...d, host, ...(d.blocking ? { blocking: d.blocking.map((x) => ref(host, x)) } : {}), ...(d.work ? { work: d.work.map((w) => (w.thread ? { ...w, thread: ref(host, w.thread) } : w)) } : {}) };
}

/** One host's state with the host it came from. */
export interface HostResult {
  host: HostInfo & { id: HostId };
  state: StateDTO;
}

/** What the store reads on a (re)load (decision 0031 2.5): the front's own state and each host's, by install id, its
 *  records stamped. Nothing is merged across hosts: each host keeps its own threads, projects, profiles, actions,
 *  deploy and stall. `front` names the front for the three uses of 2.6 only. */
export interface Snapshot {
  now: string;
  user: string;
  buildId?: string;
  front: { id: string; name: string };
  hosts: HostInfo[];
  projectOrder?: string[];
  hostMarks?: StateDTO["hostMarks"];
  /** Decision 0047: replicated project groups */
  projectGroups?: ProjectGroup[];
  /** V0.readonly-client: this device is read-only */
  readOnly?: boolean;
  /** V0.passkey-unlock: its unlock; never kept in the cache (it ends by itself) */
  lock?: LockState;
  /** V0.owner-words: threads the hosts listed are still being read, so one that is not here may still come */
  filling?: boolean;
  /** each addressable host's own state, by install id */
  states: Record<string, StateDTO>;
}

/** One host's state as the store keeps it: its records stamped with the host, its deploy and stall named by it. */
function stampState(state: StateDTO, h: HostInfo & { id: HostId }): StateDTO {
  return {
    ...state,
    threads: (state.threads ?? []).map((t) => stampThread(t, h)),
    projects: (state.projects ?? []).map((p) => stampProject(p, h)),
    deploy: state.deploy ? stampDeploy(state.deploy, h.id) : null,
    ...(state.stall && typeof state.stall === "object" ? { stall: { ...(state.stall as object), host: h.name } } : {}),
    ...(state.trains ? { trains: stampTrains(state.trains, h.id) } : {}),
    ...(state.goals ? { goals: stampGoals(state.goals, h.id) } : {}),
    ...(state.stacks ? { stacks: stampStacks(state.stacks, h.id) } : {}),
    ...(state.liveSlots ? { liveSlots: stampLiveSlots(state.liveSlots, h.id) } : {}),
  };
}

/** The front's state and every host's, in the shape the store reads. */
export function snapshotOf(front: FrontState, results: HostResult[]): Snapshot {
  const states: Record<string, StateDTO> = {};
  for (const { host, state } of results) states[host.id] = stampState(state, host);
  return {
    now: front.now,
    user: front.user,
    ...(front.buildId ? { buildId: front.buildId } : {}),
    front: front.front,
    hosts: front.hosts,
    ...(front.hostMarks ? { hostMarks: front.hostMarks } : {}),
    ...(front.projectOrder ? { projectOrder: front.projectOrder } : {}),
    ...(front.projectGroups ? { projectGroups: front.projectGroups } : {}),
    ...(front.readOnly ? { readOnly: true } : {}),
    ...(front.lock ? { lock: front.lock } : {}),
    states,
  };
}

/** A frame of a host's stream names the host by install id: the host's row, or undefined for one not listed. */
export function hostOfFrame(hosts: HostInfo[], frame: { host?: unknown }): (HostInfo & { id: HostId }) | undefined {
  return typeof frame.host === "string" && frame.host ? addressable(hosts).find((h) => h.id === frame.host) : undefined;
}

/** Whether the hosts that are reachable changed: then every host's state is read again (a thread's offline stamp and
 *  the records of a host that came back change with it). */
export function reachabilityChanged(before: HostInfo[], after: HostInfo[]): boolean {
  const key = (hs: HostInfo[]) => hs.map((h) => `${h.id ?? ""}:${h.online ? 1 : 0}`).sort().join(",");
  return key(before) !== key(after);
}

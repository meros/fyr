// Pure state store: reducer functions over the API DTOs. No I/O, no clock reads (time is passed in).
import type { LockState } from "./unlock.ts";
import { needsGroup, needsGroupRank } from "./rows.ts";
import { linkProjects, orderProjects } from "./projects.ts";
import type { QueueEntry } from "./slot-queue.ts";
import type { HostInfo } from "./hosts.ts";
import type { OwnerMarks } from "./host-mark.ts";
import type { DeployProgress } from "./deploy.ts";
import { decodeStall, type StallInfo } from "./stall.ts";
import { decodeTrains, type TrainInfo } from "./train.ts";
import { decodeGoals, type Goal } from "./goals.ts";
import { decodeProject, decodeState, decodeThread } from "./decode.ts";
import { asHostId, type HostId } from "./hostid.ts";
import type { Snapshot } from "./hostfeed.ts";

import type { ActionInfo, AttentionState, FyrEvent, Profile, Project, ProjectGroup, ProviderPolicy, StateDTO, Thread, ThreadDTO } from "./types.ts";
import { decodeGroupProviders, decodeProjectGroups } from "./project-groups.ts";

export type SectionKey = "needs" | "seen" | "working" | "snoozed" | "settled";

/** V0.your-move, V0.ux-inbox-vocabulary-queue: five linear sections whose visual order matches g1–g5.
 *  Finished merges unread and seen (unread sorted first with bold title + unread dot, then seen); Moving without you
 *  holds running, waiting and queued threads (V0.queue-in-moving). */
export const SECTIONS: { key: SectionKey; label: string; short: string; state: AttentionState; g?: number }[] = [
  { key: "needs", label: "Your move", short: "Yours", state: "asking", g: 1 },
  { key: "seen", label: "Finished", short: "Finished", state: "seen", g: 2 },
  { key: "working", label: "Moving without you", short: "Moving", state: "working", g: 3 },
  { key: "snoozed", label: "Snoozed", short: "Snoozed", state: "snoozed", g: 4 },
  { key: "settled", label: "Settled", short: "Settled", state: "settled", g: 5 },
];

export type Conn = "connecting" | "live" | "offline";

/** Decision 0031 2.4, 2.6: the connection is the browser's link to Fyr, the same words through every front: the rail's
 *  foot and the phone's header (short) and their tooltips. Whether a host is reachable is its own line. */
export function connLabel(c: Conn): string {
  return c === "live" ? "Connected" : c === "offline" ? "Offline" : "Connecting…";
}
export function connWords(c: Conn): string {
  return c === "live" ? "Connected to Fyr" : c === "offline" ? "Fyr is not reachable, retrying" : "Connecting…";
}

/** Decision 0031 2.5 (slice 2b, V0.client-per-host): what the client keeps of one host, as that host sent it. Nothing here is another host's,
 *  and nothing is merged: a thread's actions and profiles are read from its own host's. */
interface HostState {
  /** the host's threads by ref */
  threads: Record<string, Thread>;
  /** the host's project records, each stamped with the host (a linked project is one record per host, decision 0034) */
  projects: Project[];
  profiles: Profile[];
  actions: ActionInfo[];
  /** V0.39: an update of Fyr on this host */
  deploy: DeployProgress | null;
  /** V0.147: the host's newest stall */
  stall: StallInfo | null;
  /** V0.merge-train: the host's merge trains */
  trains: TrainInfo[];
  /** V0.goals-client: the host's goals, the open ones and those finished lately */
  goals: Goal[];
  /** Decision 0047: host-local group provider policies keyed by group id */
  groupProviders: Record<string, ProviderPolicy>;
}

export function emptyHost(): HostState {
  return { threads: {}, projects: [], profiles: [], actions: [], deploy: null, stall: null, trains: [], goals: [], groupProviders: {} };
}

export interface Store {
  loaded: boolean;
  /** The stream's state as it is: what refetches and syncs follow (a drop leaves live at once, see resumeFrom). */
  conn: Conn;
  /** V0.stream-liveness: the connection as the screens show it. It follows conn, but keeps "live" through a drop
   *  shorter than CONN_GRACE_MS (a host restart for an update, a tab switch, a network handover), so a blip does not
   *  flash Offline, put up the Reconnecting strip or turn Settings read-only under the owner. */
  connShown: Conn;
  /** server clock minus client clock, ms */
  clockOffset: number;
  user: string;
  /** Decision 0031 2.6: the front this browser is connected through. Read for Settings → This device and the update
   *  banner (`bannerDeploy`) only; no host is the front's, and nothing falls back to it. */
  front: { id: string; name: string };
  /** V0.171: the owner's host marks by install id */
  hostMarks: OwnerMarks;
  /** V0.51: the front's hosts, in the owner's order */
  hostList: HostInfo[];
  /** Slice 2b: each host's own state, by install id. The lists the screens draw are selectors over it (`viewOf`). */
  hosts: Record<HostId, HostState>;
  /** V0.121: the owner's project order; null until set (by name then) */
  projectOrder: string[] | null;
  /** V0.readonly-client: this device is read-only (the front says so in its state) */
  readOnly: boolean;
  /** V0.passkey-unlock: when its unlock ends, whether it can unlock here, its window to set one up */
  lock: LockState;
  /** Decision 0047: replicated project groups, sorted by name */
  projectGroups: ProjectGroup[];
  /** timeline events per thread ref, oldest first; only for the threads opened last (`openTimeline`), in the order
   *  they were opened */
  events: Record<string, FyrEvent[]>;
  /** The last seq of each loaded timeline when the stream left live: a refetch starts there, not after the
   * events the new stream already appended (review 2026-11-15). Cleared per thread once refetched. */
  resumeFrom: Record<string, number>;
  /** Counts the times the front's own link to a host's stream was made again while this browser's stream stayed live
   *  (`setHosts`): the events the host sent in between never reached the front, so the open timeline is refetched
   *  from its resume point when this changes. */
  resync: number;
}

/** What the screens read: the store with the lists over every host (decision 0031 2.5: the inbox, the board, the
 *  project list and the filters are selectors over the hosts). `threads` is keyed by ref, so two hosts' records never
 *  meet; `projects` is in the owner's order, a linked project once (decision 0034); `stalls` one per host. */
export interface View extends Store {
  threads: Record<string, Thread>;
  projects: Project[];
  stalls: StallInfo[];
  /** V0.merge-train: every host's trains */
  trains: TrainInfo[];
  /** V0.goals-client: every host's goals */
  goals: Goal[];
  /** Decision 0047: host-local group provider policies by host id -> group id */
  groupProvidersByHost: Record<string, Record<string, ProviderPolicy>>;
}

export function initialStore(): Store {
  return {
    loaded: false,
    conn: "connecting",
    connShown: "connecting",
    clockOffset: 0,
    user: "",
    front: { id: "", name: "" },
    hostMarks: {},
    hostList: [],
    hosts: {},
    projectOrder: null,
    readOnly: false,
    lock: {},
    projectGroups: [],
    events: {},
    resumeFrom: {},
    resync: 0,
  };
}

// ---- selectors over the hosts ----

/** The hosts' states in the owner's order (a host the list no longer names last, so its records still show until the
 *  next state drops them). */
function hostStates(s: Pick<Store, "hosts" | "hostList">): [HostId, HostState][] {
  const out: [HostId, HostState][] = [];
  const seen = new Set<string>();
  for (const h of s.hostList) {
    const st = h.id ? s.hosts[h.id] : undefined;
    if (h.id && st && !seen.has(h.id)) (seen.add(h.id), out.push([h.id, st]));
  }
  for (const [id, st] of Object.entries(s.hosts) as [HostId, HostState][]) if (!seen.has(id)) out.push([id, st]);
  return out;
}

/** Every host's threads by ref. */
export function allThreads(s: Pick<Store, "hosts" | "hostList">): Record<string, Thread> {
  const states = hostStates(s);
  if (states.length === 0) return {};
  if (states.length === 1) return states[0][1].threads;
  const out: Record<string, Thread> = {};
  for (let i = 0; i < states.length; i++) Object.assign(out, states[i][1].threads);
  return out;
}

/** Every host's project records, in host order. */
export function allRecords(s: Pick<Store, "hosts" | "hostList">): Project[] {
  return hostStates(s).flatMap(([, st]) => st.projects);
}

const viewCache = new WeakMap<Store, View>();
const threadsCache = new WeakMap<Store["hosts"], { hostList: HostInfo[]; threads: Record<string, Thread> }>();
const listsCache = new WeakMap<
  HostInfo[],
  { parts: unknown[]; projects: View["projects"]; stalls: View["stalls"]; trains: View["trains"]; goals: View["goals"]; groupProvidersByHost: View["groupProvidersByHost"] }
>();

/** The store as the screens read it. The lists are rebuilt only when the hosts' states, the host list or the order change. */
export function viewOf(s: Store): View {
  const cachedView = viewCache.get(s);
  if (cachedView) return cachedView;
  const cachedThreads = threadsCache.get(s.hosts);
  const threads = cachedThreads && cachedThreads.hostList === s.hostList ? cachedThreads.threads : allThreads(s);
  threadsCache.set(s.hosts, { hostList: s.hostList, threads });
  // V0.app-state-renders: what the projects, stalls and trains are made of. A thread's update gives the hosts a new object but
  // keeps each host's projects, stall and trains, so the lists (and every row that reads a project) keep their identity.
  const parts: unknown[] = [s.projectOrder];
  for (const [id, st] of hostStates(s)) parts.push(id, st.projects, st.stall, st.trains, st.goals, st.groupProviders);
  const prevLists = listsCache.get(s.hostList);
  const sameLists = !!prevLists && prevLists.parts.length === parts.length && prevLists.parts.every((x, i) => x === parts[i]);
  const projects = sameLists ? prevLists.projects : linkProjects(orderProjects(allRecords(s), s.projectOrder), s.hostList);
  const stalls = sameLists ? prevLists.stalls : hostStates(s).flatMap(([, st]) => (st.stall ? [st.stall] : []));
  const trains = sameLists ? prevLists.trains : hostStates(s).flatMap(([, st]) => st.trains ?? []);
  const goals = sameLists ? prevLists.goals : hostStates(s).flatMap(([, st]) => st.goals);
  const groupProvidersByHost = sameLists
    ? prevLists.groupProvidersByHost
    : Object.fromEntries(hostStates(s).map(([id, st]) => [id, st.groupProviders]));
  if (!sameLists) listsCache.set(s.hostList, { parts, projects, stalls, trains, goals, groupProvidersByHost });
  const v: View = { ...s, threads, projects, stalls, trains, goals, groupProvidersByHost };
  viewCache.set(s, v);
  return v;
}

/** The profiles of one host; none for a host the store does not have. */
export function profilesOn(s: Pick<Store, "hosts">, host: HostId | undefined): Profile[] {
  return (host && s.hosts[host]?.profiles) || [];
}

const EMPTY_PROFILES_BY_HOST: Record<string, Profile[]> = Object.freeze({});
const profilesByHostsObj = new WeakMap<Store["hosts"], Record<string, Profile[]>>();
const profilesByFirstList = new WeakMap<Profile[], { ids: string[]; lists: Profile[][]; out: Record<string, Profile[]> }>();

/** Every host's profiles by install id (hosts.ts `HostProfiles`): a thread's provider is looked up on its own host.
 *  V0.app-state-renders: the same object while every host keeps its profiles, so a thread's update (a new hosts object)
 *  does not re-render every row that names a provider. */
export function profilesByHost(s: Pick<Store, "hosts">): Record<string, Profile[]> {
  const cached = profilesByHostsObj.get(s.hosts);
  if (cached) return cached;
  const entries = Object.entries(s.hosts) as [HostId, HostState][];
  if (!entries.length) {
    profilesByHostsObj.set(s.hosts, EMPTY_PROFILES_BY_HOST);
    return EMPTY_PROFILES_BY_HOST;
  }
  const first = entries[0][1].profiles;
  const prev = profilesByFirstList.get(first);
  if (prev && prev.ids.length === entries.length && entries.every(([id, st], i) => prev.ids[i] === id && prev.lists[i] === st.profiles)) {
    profilesByHostsObj.set(s.hosts, prev.out);
    return prev.out;
  }
  const out: Record<string, Profile[]> = {};
  const ids: string[] = [];
  const lists: Profile[][] = [];
  for (const [id, st] of entries) {
    out[id] = st.profiles;
    ids.push(id);
    lists.push(st.profiles);
  }
  profilesByFirstList.set(first, { ids, lists, out });
  profilesByHostsObj.set(s.hosts, out);
  return out;
}

/** Decision 0031 2.6 (2): the update banner is the update of the host the front runs in: that host's own deploy. */
export function bannerDeploy(s: Pick<Store, "hosts" | "front">): DeployProgress | null {
  return s.hosts[s.front.id as HostId]?.deploy ?? null;
}

/** The host whose state has the thread, or undefined: a thread the store does not have has no host to ask. */
export function hostOfThread(s: Pick<Store, "hosts">, id: string): HostId | undefined {
  for (const [h, st] of Object.entries(s.hosts) as [HostId, HostState][]) if (st.threads[id]) return h;
  return undefined;
}

/** V0.idle-cpu: the sorts compare by these times, so each update parsed the same few thousand ISO strings tens of
 *  thousands of times. They are kept parsed; the map starts over when it grows past what the threads hold. */
const parsed = new Map<string, number>();
function ts(s: string | null | undefined): number {
  if (!s) return 0;
  let n = parsed.get(s);
  if (n === undefined) {
    if (parsed.size > 20_000) parsed.clear();
    n = Date.parse(s);
    if (Number.isNaN(n)) n = 0;
    parsed.set(s, n);
  }
  return n;
}

/** Keep the newer of two versions of a thread: by rev when both carry one, else by updatedAt (equal replaces). */
export function newer(cur: ThreadDTO | undefined, next: ThreadDTO): boolean {
  if (!cur) return true;
  if (typeof cur.rev === "number" && typeof next.rev === "number") return next.rev >= cur.rev;
  return ts(next.updatedAt) >= ts(cur.updatedAt);
}

/** #42: keep the newer of two versions of a project by rev (equal replaces); without a rev on both, the next one. */
function newerProject(cur: Project | undefined, next: Project): boolean {
  return !cur || typeof cur.rev !== "number" || typeof next.rev !== "number" || next.rev >= cur.rev;
}

/** One host's state from its snapshot, over what the store had of it: an upsert that arrived on the stream after
 *  subscribing but before the snapshot may be newer, and is kept. Threads missing from the snapshot are dropped (stale
 *  from an earlier connection); a project frame may have crossed the snapshot in flight (#42). */
function hostFromSnapshot(prev: HostState | undefined, raw: StateDTO, info: HostInfo, host: HostId): HostState {
  const dto = decodeState(raw, host);
  const threads: Record<string, Thread> = {};
  for (const t of dto.threads) threads[t.id] = t;
  for (const id of Object.keys(threads)) {
    const cur = prev?.threads[id];
    if (cur && cur !== threads[id] && !newer(cur, threads[id])) threads[id] = cur;
  }
  const projects = (dto.projects ?? []).map((p) => {
    const q: Project = { ...p, hostId: host };
    const cur = q.id ? prev?.projects.find((x) => x.id === q.id) : undefined;
    return cur && !newerProject(cur, q) ? cur : q;
  });
  const profiles = dto.profiles?.length ? dto.profiles : (info.profiles ?? []);
  return {
    threads,
    projects,
    profiles,
    actions: dto.actions ?? [],
    deploy: dto.deploy ?? null,
    stall: decodeStall(raw.stall, info.name),
    trains: decodeTrains(raw.trains, info.name),
    goals: decodeGoals(raw.goals, host),
    groupProviders: decodeGroupProviders(raw.groupProviders),
  };
}

export function applySnapshot(s: Store, snap: Snapshot, clientNow: number): Store {
  const hosts: Record<HostId, HostState> = {};
  for (const h of snap.hosts) {
    if (!h.id) continue; // a host older than V0.124 cannot be addressed: it is listed and has nothing
    const raw = snap.states[h.id];
    hosts[h.id] = raw ? hostFromSnapshot(s.hosts[h.id], raw, h, h.id) : (s.hosts[h.id] ?? emptyHost());
  }
  const hostGroups = snap.projectGroups ?? Object.values(snap.states).flatMap((st) => st.projectGroups ?? []);
  return {
    ...s,
    loaded: true,
    clockOffset: ts(snap.now) ? ts(snap.now) - clientNow : s.clockOffset,
    user: snap.user ?? "",
    front: { id: snap.front?.id ?? "", name: snap.front?.name ?? "" },
    hostMarks: decodeHostMarks(snap.hostMarks),
    hostList: snap.hosts ?? [],
    hosts,
    projectOrder: snap.projectOrder ?? null,
    projectGroups: decodeProjectGroups(hostGroups),
    readOnly: snap.readOnly === true,
    lock: snap.lock ?? {},
  };
}

/** The state as the device stores it (V0.38): the snapshot that applySnapshot reads back on an offline start. */
export function stateForCache(s: Store, now: string): Snapshot {
  const states: Record<string, StateDTO> = {};
  for (const [id, st] of Object.entries(s.hosts) as [HostId, HostState][]) {
    states[id] = {
      now,
      user: s.user,
      threads: Object.values(st.threads),
      projects: st.projects,
      profiles: st.profiles,
      actions: st.actions,
      deploy: st.deploy,
      ...(st.stall ? { stall: st.stall } : {}),
      ...(st.trains?.length ? { trains: st.trains } : {}),
      ...(st.goals.length ? { goals: st.goals } : {}),
      ...(Object.keys(st.groupProviders).length ? { groupProviders: st.groupProviders } : {}),
    };
  }
  return {
    now,
    user: s.user,
    front: s.front,
    hosts: s.hostList,
    ...(Object.keys(s.hostMarks).length ? { hostMarks: s.hostMarks } : {}),
    ...(s.projectOrder ? { projectOrder: s.projectOrder } : {}),
    ...(s.projectGroups.length ? { projectGroups: s.projectGroups } : {}),
    ...(s.readOnly ? { readOnly: true } : {}),
    states,
  };
}

/** One host's state changed. */
function withHost(s: Store, host: HostId, f: (h: HostState) => HostState): Store {
  const cur = s.hosts[host] ?? emptyHost();
  const next = f(cur);
  return next === cur ? s : { ...s, hosts: { ...s.hosts, [host]: next } };
}

/** A thread from the stream, into the state of the host it came in (its `hostId`, which api.ts stamps). A thread that
 *  names no host has no state to go in, and is dropped: it is not taken for some host's. */
export function upsertThread(s: Store, raw: ThreadDTO): Store {
  const host = asHostId(raw.hostId);
  if (!host) return s;
  const t = decodeThread(raw, host);
  if (!t.id) return s;
  return withHost(s, host, (h) => (newer(h.threads[t.id], t) ? { ...h, threads: { ...h.threads, [t.id]: t } } : h));
}

/** V0.ui-responsiveness: apply a coalesced batch of stream thread updates while cloning each touched host's threads map
 *  at most once (instead of copying all 200+ thread entries per message during a flush). */
export function upsertThreads(s: Store, raws: readonly ThreadDTO[]): Store {
  if (raws.length === 0) return s;
  if (raws.length === 1) return upsertThread(s, raws[0]);
  let hosts: Record<HostId, HostState> | null = null;
  const cloned = new Set<HostId>();
  for (let i = 0; i < raws.length; i++) {
    const raw = raws[i];
    const host = asHostId(raw.hostId);
    if (!host) continue;
    const t = decodeThread(raw, host);
    if (!t.id) continue;
    const curHost = (hosts ?? s.hosts)[host] ?? emptyHost();
    if (!newer(curHost.threads[t.id], t)) continue;
    if (!hosts) hosts = { ...s.hosts };
    if (!cloned.has(host)) {
      cloned.add(host);
      hosts[host] = { ...curHost, threads: { ...curHost.threads, [t.id]: t } };
    } else {
      hosts[host].threads[t.id] = t;
    }
  }
  return hosts ? { ...s, hosts } : s;
}

/** V0.stream-liveness: how long a drop from live stays out of sight (Store.connShown). */
export const CONN_GRACE_MS = 2_500;

/** The connection the screens show becomes conn (Store.connShown); the grace timer that calls it is app-connection.tsx's. */
export function showConn(s: Store): Store {
  return s.connShown === s.conn ? s : { ...s, connShown: s.conn };
}

export function setConn(s: Store, conn: Conn): Store {
  if (s.conn === conn) return s;
  if (s.conn !== "live" || conn === "live") return { ...s, conn };
  // Leaving live: remember where each loaded timeline stood. An older point (not refetched yet) stays.
  const resumeFrom = { ...s.resumeFrom };
  for (const id of Object.keys(s.events)) if (!(id in resumeFrom)) resumeFrom[id] = lastSeq(s, id);
  return { ...s, conn, resumeFrom };
}

/** Where to fetch a loaded timeline from: before a reconnect gap when there is one, else its newest seq. */
export function resumeSeq(s: Store, threadId: string): number {
  return s.resumeFrom[threadId] ?? lastSeq(s, threadId);
}

/** The timeline was refetched from `from`: forget that gap (unless a newer drop recorded another point). */
export function resumed(s: Store, threadId: string, from: number): Store {
  if (s.resumeFrom[threadId] !== from) return s;
  const { [threadId]: _, ...rest } = s.resumeFrom;
  return { ...s, resumeFrom: rest };
}

/** Events into a timeline, deduplicated by seq, oldest first (an event with a seq already there replaces it). The
 *  usual case, events newer than the last in order (a live event, the next page), appends without a sort; only events
 *  out of order or already there pay for the merge (V0.event-store). An array with nothing new is returned as it is. */
export function mergeSeq(cur: FyrEvent[], evs: FyrEvent[]): FyrEvent[] {
  if (!evs.length) return cur;
  let last = cur.length ? cur[cur.length - 1].seq : -Infinity;
  let inOrder = true;
  for (const e of evs) {
    if (!(e.seq > last)) {
      inOrder = false;
      break;
    }
    last = e.seq;
  }
  if (inOrder) return cur.concat(evs);
  const bySeq = new Map<number, FyrEvent>();
  for (const e of cur) bySeq.set(e.seq, e);
  for (const e of evs) bySeq.set(e.seq, e);
  return [...bySeq.values()].sort((a, b) => a.seq - b.seq);
}

/** Merge events for a thread (`mergeSeq`); `replace` starts the timeline over from `evs`. */
export function mergeEvents(s: Store, threadId: string, evs: FyrEvent[], replace = false): Store {
  const cur = s.events[threadId];
  const list = replace ? mergeSeq([], evs) : mergeSeq(cur ?? [], evs);
  if (list === cur) return s;
  return { ...s, events: { ...s.events, [threadId]: list } };
}

/** V0.event-store: how many timelines stay in memory: the open thread's and the ones opened just before it. Another
 *  thread opened again draws from the device's copy (cache.ts) and fetches what is newer. */
export const EVENTS_KEPT = 4;

/** V0.event-store: `id` is opened. Its timeline becomes the newest opened, and the timelines beyond the `keep` newest
 *  opened are dropped, with their reconnect points: a dropped timeline takes no more live events. The order is the
 *  insertion order of `events` (its keys are refs, never integer-like, so the order is kept as inserted). */
export function openTimeline(s: Store, id: string, keep = EVENTS_KEPT): Store {
  const others = Object.keys(s.events).filter((k) => k !== id);
  const has = id in s.events;
  const drop = others.slice(0, Math.max(0, others.length - (keep - 1)));
  const ids = Object.keys(s.events);
  if (!drop.length && (!has || ids[ids.length - 1] === id)) return s;
  const gone = new Set(drop);
  const events: Record<string, FyrEvent[]> = {};
  for (const k of others) if (!gone.has(k)) events[k] = s.events[k];
  if (has) events[id] = s.events[id];
  let resumeFrom = s.resumeFrom;
  if (drop.some((k) => k in resumeFrom)) {
    resumeFrom = { ...resumeFrom };
    for (const k of drop) delete resumeFrom[k];
  }
  return { ...s, events, resumeFrom };
}

/** A live event: only kept when that thread's timeline is loaded (it is fetched in full on open). */
export function liveEvent(s: Store, e: FyrEvent): Store {
  if (!s.events[e.subject]) return s;
  return mergeEvents(s, e.subject, [e]);
}

export function lastSeq(s: Store, threadId: string): number {
  const l = s.events[threadId];
  return l && l.length ? l[l.length - 1].seq : 0;
}

// ---- sections and order ----

function activity(t: Thread): number {
  return ts(t.activityAt) || ts(t.updatedAt);
}

/** When the thread's work started: the run, else (waiting) the earliest running agent; 0 when unknown. */
function workStartedAt(t: Thread): number {
  const run = ts(t.runStartedAt);
  if (run) return run;
  const starts = t.tasks.filter((x) => x.status === "running").map((x) => ts(x.startedAt)).filter((n) => n > 0);
  return starts.length ? Math.min(...starts) : 0;
}

/** V0.stable-groups: where a thread stands in its group's order (still-list.ts `trackArrivals`). `key` is the group
 *  (Your move's group, Working or Unread); `at` is when the thread came there. */
export interface Arrival {
  key: string;
  at: number;
}

/** The thread's own time in its group: the run's start in Working, else the last activity. Used on a first sight (a
 *  reload) and where no arrival is kept (search). */
export function naturalAt(t: Thread): number {
  return (sectionOf(t) === "working" && workStartedAt(t)) || activity(t);
}

function compareId(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

/** V0.stable-groups: oldest arrival first, so a new row goes to the bottom and nothing a thread does moves it within its
 *  group. Your move keeps its groups (V0.your-move) and orders by arrival inside each. Amends V0.26 (Working newest
 *  started first), V0.207 (Unread newest first) and the state order inside a Your move group. */
function compareArrival(arrivals: Readonly<Record<string, Arrival>>): (a: Thread, b: Thread) => number {
  const at = (t: Thread) => arrivals[t.id]?.at ?? naturalAt(t);
  return (a, b) => at(a) - at(b) || compareId(a.id, b.id);
}

function compareNeeds(arrivals: Readonly<Record<string, Arrival>> = {}): (a: Thread, b: Thread) => number {
  const byArrival = compareArrival(arrivals);
  return (a, b) => needsGroupRank(a) - needsGroupRank(b) || byArrival(a, b);
}

function compareActivityDesc(a: Thread, b: Thread): number {
  return activity(b) - activity(a) || compareId(a.id, b.id);
}

/** V0.snoozed-wake-order: Snoozed, the thread that wakes first on top. A snooze until work is done has no wake time
 *  of its own (its snoozeUntil is only the cap), so it goes after the timed ones, as the section's "next:" hint leaves it
 *  out; ties by newest activity. */
function compareWake(a: Thread, b: Thread): number {
  const wake = (t: Thread) => (t.view?.snoozeWhenDone ? Infinity : ts(t.view?.snoozeUntil) || Infinity);
  const wa = wake(a);
  const wb = wake(b);
  return (wa === wb ? 0 : wa < wb ? -1 : 1) || compareActivityDesc(a, b);
}

/** V0.207: Seen, the thread read last first. Reading is the owner's act, so nothing else moves a row here. */
function compareSeen(a: Thread, b: Thread): number {
  return (ts(b.view?.seenAt) || activity(b)) - (ts(a.view?.seenAt) || activity(a)) || compareId(a.id, b.id);
}

/** Each section's threads, pinned ones included (counts and badges follow attention), and `pinned`: the pinned threads
 * in the normal order (section order, then the section's own order), which the lists draw above every section (V0.104). */
export type Sections = Record<SectionKey, Thread[]> & { pinned: Thread[] };

/** Sections that show only their header line until opened (the design draws Snoozed and Settled this way). */
export const COLLAPSED_BY_DEFAULT: SectionKey[] = ["snoozed", "settled"];

/** Whether a section is unfolded: the owner's choice, else open unless collapsed by default. */
export function isOpen(k: SectionKey, open: Partial<Record<SectionKey, boolean>>): boolean {
  return open[k] ?? !COLLAPSED_BY_DEFAULT.includes(k);
}

export function isPinned(t: Thread): boolean {
  return !!t.pinnedAt;
}

/** V0.189, V0.ux-inbox-vocabulary-queue: a finished thread the owner has not looked at (state "done" in section "seen"). */
export function isUnread(t: Thread): boolean {
  return t.attention?.section === "seen" && t.attention?.state === "done";
}

/** V0.settle-subgroup, V0.162: the Your move -> Settle threads that can settle (a pinned one is listed so the bulk
 *  settle counts it, and left out of the settle). `any` says whether the "Settle all" button shows on the Settle
 *  sub-group header. One rule for both fronts. */
export function settleGroupToSettle(needs: readonly Thread[]): { ids: string[]; any: boolean } {
  const group = needs.filter(
    (t) =>
      t.attention.section === "needs" &&
      needsGroup(t) === "settle" &&
      (isPinned(t) || (!t.running && isAvailable(t, "thread.settle"))),
  );
  return { ids: group.map((t) => t.id), any: group.some((t) => !isPinned(t)) };
}

/** V0.ux-inbox-vocabulary-queue, V0.189: Finished's "Settle all" sweeps seen threads while excluding unread and pinned
 *  threads (passing `sweep: true` to bulkSettle so kept unread/pinned counts show in the toast). One rule for both fronts. */
export function finishedToSettle(seen: readonly Thread[]): { ids: string[]; any: boolean } {
  const group = seen.filter((t) => !t.goal && (isPinned(t) || isUnread(t) || (!t.running && isAvailable(t, "thread.settle"))));
  return { ids: group.map((t) => t.id), any: seen.some((t) => !isPinned(t) && !isUnread(t) && !t.running && isAvailable(t, "thread.settle")) };
}

/** A section's rows under the pinned block: the section without its pinned threads. */
export function unpinned(list: Thread[]): Thread[] {
  return list.filter((t) => !isPinned(t));
}

/** V0.ux-inbox-vocabulary-queue: the five linear sections match the host's section keys directly; Finished ("seen") holds
 *  both unread (`state: "done"`) and seen (`state: "seen"`) threads, with unread sorted first. */
export function sectionOf(t: Thread): SectionKey | null {
  switch (t.attention?.section) {
    case "needs":
    case "seen":
    case "working":
    case "snoozed":
    case "settled":
      return t.attention.section;
    default:
      return null; // archived or unknown: hidden
  }
}

/** The threads the hosts' heavy-job queues hold (waiting for room or to grow their slot), by id. */
export function queuedIds(queue: readonly QueueEntry[]): Set<string> {
  return new Set(queue.filter((e) => !e.priority).map((e) => e.owner));
}

/** V0.queue-in-moving (replaces V0.137's own section): a thread the queue holds moves without the owner, so it is in
 *  Moving without you, wherever its attention would put it (a turn that ended on the wait is not finished:
 *  V0.grow-waits-moving), except in Your move, where the owner acts on it first. It keeps its place there by arrival like
 *  any other row; its place in the queue is on its line, and the owner reorders the queue from the section's header.
 *  V0.stable-groups: `arrivals` (still-list.ts) is when each thread came into its group: Your move (inside each group),
 *  Moving and unread rows in Finished are oldest first by that time, so a new row goes last and later activity does not
 *  move a row. V0.ux-inbox-vocabulary-queue: Finished sorts unread rows first (by arrival), followed by seen rows (by seenAt). */
export function sections(threads: Record<string, Thread>, queue: readonly QueueEntry[] = [], arrivals: Readonly<Record<string, Arrival>> = {}): Sections {
  const out: Sections = { needs: [], seen: [], working: [], snoozed: [], settled: [], pinned: [] };
  const queued = queue.length ? queuedIds(queue) : null;
  for (const id in threads) {
    const t = threads[id];
    const k = sectionOf(t);
    if (k && k !== "needs" && queued?.has(t.id)) out.working.push(t);
    else if (k) out[k].push(t);
  }
  const byArrival = compareArrival(arrivals);
  if (out.needs.length > 1) out.needs.sort(compareNeeds(arrivals));
  if (out.seen.length > 1)
    out.seen.sort((a, b) => {
      const ua = isUnread(a);
      const ub = isUnread(b);
      if (ua !== ub) return ua ? -1 : 1;
      return ua ? byArrival(a, b) : compareSeen(a, b);
    });
  if (out.working.length > 1) out.working.sort(byArrival);
  if (out.snoozed.length > 1) out.snoozed.sort(compareWake);
  if (out.settled.length > 1) out.settled.sort(compareActivityDesc);
  for (let i = 0; i < SECTIONS.length; i++) {
    const list = out[SECTIONS[i].key];
    for (let j = 0; j < list.length; j++) if (isPinned(list[j])) out.pinned.push(list[j]);
  }
  return out;
}

/** Flat order used by j/k: the pinned threads, then the fixed section order. A limit counts a section's unpinned rows. */
export function flatOrder(sec: Sections, limits?: Partial<Record<SectionKey, number>>): string[] {
  const ids: string[] = [];
  for (let i = 0; i < sec.pinned.length; i++) ids.push(sec.pinned[i].id);
  for (let i = 0; i < SECTIONS.length; i++) {
    const key = SECTIONS[i].key;
    const list = sec[key];
    const lim = limits?.[key] ?? Infinity;
    if (lim <= 0) continue;
    let added = 0;
    for (let j = 0; j < list.length && added < lim; j++) {
      const t = list[j];
      if (!isPinned(t)) {
        ids.push(t.id);
        added++;
      }
    }
  }
  return ids;
}

/** Search: every word of the query (any case, any order; V0.ai-search) in the title, the project or `#<PR number>`. */
export function matchesQuery(t: Thread, q: string): boolean {
  const text = `${t.title} ${t.project} ${t.pr ? "#" + t.pr.number : ""}`.toLowerCase();
  return q.toLowerCase().split(/\s+/).every((w) => text.includes(w));
}

export function isAvailable(t: Thread | undefined, action: string): boolean {
  return !!t && !(action in t.unavailable);
}

export function unavailableReason(t: Thread | undefined, action: string): string | undefined {
  if (!t) return "No thread";
  return t.unavailable[action];
}

// ---- undo of deferred actions (settle, archive, snooze) ----

/** The desktop's Undo toast. Longer than the phone's PHONE_UNDO_MS (mobile.ts): a pointer has farther to travel. */
export const UNDO_MS = 6000;

type UndoKind = "settle" | "archive" | "snooze";

export interface UndoEntry {
  kind: UndoKind;
  threadIds: string[];
  at: number;
  label: string;
  /** V0.project-archive: an undo that is not a thread command (a project's Unarchive); the error, or null */
  run?: () => Promise<string | null>;
}

const INVERSE: Record<UndoKind, string> = {
  settle: "thread.unsettle",
  archive: "thread.unarchive",
  snooze: "thread.unsnooze",
};

export function undoKindOf(action: string): UndoKind | null {
  if (action === "thread.settle" || action === "thread.settleWhenDone") return "settle";
  if (action === "thread.archive") return "archive";
  if (action === "thread.snooze" || action === "thread.snoozeWhenDone" || action === "thread.snoozeUntilWait") return "snooze";
  return null;
}

/** The toast's verb for an undoable action. */
export function undoVerb(kind: UndoKind): string {
  return kind === "settle" ? "Settled" : kind === "archive" ? "Archived" : "Snoozed";
}

export function recordUndo(kind: UndoKind, threadIds: string[], now: number, label?: string): UndoEntry {
  const n = threadIds.length;
  const verb = undoVerb(kind);
  return { kind, threadIds, at: now, label: label ?? (n === 1 ? verb : `${verb} ${n} threads`) };
}

/** V0.162, V0.settle-subgroup: a bulk settle (⇧E, Settle all, the phone's Settle N) takes the threads that can settle
 *  and leaves the pinned ones out: no settle, no unpin. `kept` counts the pinned threads it left. V0.189: a `sweep` (⇧E
 *  on a section) also leaves Unread out, what the owner has not read is not swept away (`unread` counts them); threads
 *  the owner picked one by one are their explicit choice and settle even when unread. */
export function bulkSettle(threads: Thread[], sweep = false): { ids: string[]; kept: number; unread: number; running: number } {
  const ids: string[] = [];
  let kept = 0;
  let unread = 0;
  let running = 0; // V0.203: only a thread's own Settle stops its run
  for (const t of threads) {
    if (isPinned(t)) kept++;
    else if (t.running) running++;
    else if (sweep && isUnread(t)) unread++;
    else if (isAvailable(t, "thread.settle")) ids.push(t.id);
  }
  return { ids, kept, unread, running };
}

/** V0.189: the phone's Select all is a sweep: it picks every row but the unread ones (a pinned one stays picked, the
 *  settle counts it as pinned), so "Settle N" counts what it will settle and a row tapped afterwards is the owner's pick.
 *  V0.203: a running row is left out too, a bulk settle does not take it. */
export function selectAllIds(threads: Thread[]): string[] {
  return threads.filter((t) => !t.goal && (isPinned(t) || (!t.running && !isUnread(t)))).map((t) => t.id);
}

/** V0.189: the unread threads a Select all left out and the owner has not picked since, for the toast. */
export function sweptUnread(threads: Thread[], picked: ReadonlySet<string>): number {
  return threads.filter((t) => !t.goal && !isPinned(t) && isUnread(t) && !picked.has(t.id)).length;
}

/** The toast after a bulk settle: "Settled 7 threads; 1 pinned thread kept". */
export function bulkSettleText(settled: number, kept: number, unread = 0, running = 0): string {
  const head = settled === 0 ? "Nothing settled" : settled === 1 ? "Settled" : `Settled ${settled} threads`;
  const left = [kept && `${kept} pinned`, unread && `${unread} unread`].filter(Boolean).join(" and ");
  const parts = [head, left && `${left} ${kept + unread === 1 ? "thread" : "threads"} kept`, running && `${running} still running`];
  return parts.filter(Boolean).join("; ");
}

export function undoLive(u: UndoEntry | null, now: number, windowMs = UNDO_MS): boolean {
  return !!u && now - u.at < windowMs;
}

interface PlannedCommand {
  action: string;
  threadId?: string;
  args?: Record<string, unknown>;
}

/** The commands that undo the entry, or null when there is nothing to undo or the window has passed. */
export function undoCommands(u: UndoEntry | null, now: number, windowMs = UNDO_MS): PlannedCommand[] | null {
  if (!u || !undoLive(u, now, windowMs)) return null;
  return u.threadIds.map((id) => ({ action: INVERSE[u.kind], threadId: id }));
}

// ---- snooze presets (local time), one list for desktop and phone (SPEC 0.5 V0.67) ----

export interface SnoozePreset {
  label: string;
  until: Date;
  /** "15:41", "today 18:00", "Sun 06:00" */
  when: string;
}

function hm(d: Date): string {
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

/** The hour "morning" means in the snooze list: the presets' and the date and time field's start (snooze.ts). */
export const SNOOZE_MORNING_H = 6;

/** In 1 hour, in 3 hours, this evening (only before 17:00), tomorrow morning, Monday morning (a week ahead on a Monday). */
export function snoozePresets(now: Date): SnoozePreset[] {
  const out: SnoozePreset[] = [];
  const in1 = new Date(now.getTime() + 3600_000);
  const in3 = new Date(now.getTime() + 3 * 3600_000);
  out.push({ label: "In 1 hour", until: in1, when: hm(in1) });
  out.push({ label: "In 3 hours", until: in3, when: hm(in3) });
  if (now.getHours() < 17) {
    const ev = new Date(now);
    ev.setHours(18, 0, 0, 0);
    out.push({ label: "This evening", until: ev, when: "today 18:00" });
  }
  const tm = new Date(now);
  tm.setDate(now.getDate() + 1);
  tm.setHours(SNOOZE_MORNING_H, 0, 0, 0);
  out.push({ label: "Tomorrow morning", until: tm, when: `${DAYS[tm.getDay()]} 06:00` });
  const mon = new Date(now);
  mon.setDate(now.getDate() + (((8 - now.getDay()) % 7) || 7));
  mon.setHours(SNOOZE_MORNING_H, 0, 0, 0);
  out.push({ label: "Monday morning", until: mon, when: `${DAYS[mon.getDay()]} 06:00` });
  return out;
}

/** The desktop keys 1–5: the preset at that place in the list shown, or null. */
export function presetForKey<T extends SnoozePreset>(presets: T[], key: string): T | null {
  return /^[1-9]$/.test(key) ? (presets[Number(key) - 1] ?? null) : null;
}

/** A project from the stream (`event: project`, V0.23), into its host's records: replace by id unless older (#42), or
 *  add; `{id, deleted: true}` removes it (V0.58). A project that names no host is dropped. */
export function upsertProject(s: Store, raw: Project): Store {
  const host = asHostId(raw.hostId);
  if (!host) return s;
  return withHost(s, host, (h) => {
    const records = h.projects;
    if (raw.deleted) return raw.id && records.some((x) => x.id === raw.id) ? { ...h, projects: records.filter((x) => x.id !== raw.id) } : h;
    const p = { ...decodeProject(raw), hostId: host };
    const i = records.findIndex((x) => (p.id ? x.id === p.id : x.name === p.name));
    if (i >= 0 && !newerProject(records[i], p)) return h;
    return { ...h, projects: i >= 0 ? records.map((x, j) => (j === i ? p : x)) : [...records, p] };
  });
}

/** V0.121: the owner's project order changed (the front's `projectOrder` event, or this device's own move). */
export function setProjectOrder(s: Store, ids: string[]): Store {
  return { ...s, projectOrder: ids };
}

/** Decision 0047: replicated project groups changed (the front's `projectGroups` event). */
export function setProjectGroups(s: Store, groups: ProjectGroup[]): Store {
  return { ...s, projectGroups: decodeProjectGroups(groups) };
}

/** Decision 0047: a host's host-local group provider policies changed (`groupProviders` event). */
export function setGroupProviders(s: Store, host: HostId, gp: Record<string, ProviderPolicy>): Store {
  return withHost(s, host, (h) => ({ ...h, groupProviders: decodeGroupProviders(gp) }));
}

/** The front's list of hosts changed: a linked project shows its first online member (decision 0034, `viewOf`). */
export function setHosts(s: Store, hosts: HostInfo[]): Store {
  const relinked = relinkedHosts(s.hostList, hosts);
  if (!relinked.length || s.conn !== "live") return { ...s, hostList: hosts };
  // The front follows each host's stream and relays its events. When that link drops and is made again at once (the
  // host dropped the front as a slow subscriber, a network blip), the front reloads the host's state but the events
  // sent in between are gone, and this browser's own stream never left live. The front marks the new link with a new
  // `since`: each loaded timeline of that host is refetched from where it stands now, as after a drop of our own.
  const resumeFrom = { ...s.resumeFrom };
  for (const id of Object.keys(s.events)) if (!(id in resumeFrom) && relinked.some((h) => id.startsWith(`${h}/`))) resumeFrom[id] = lastSeq(s, id);
  return { ...s, hostList: hosts, resumeFrom, resync: s.resync + 1 };
}

/** The hosts that were online and are online again with a new `since`: the front's link to them was made again. */
export function relinkedHosts(before: readonly HostInfo[], after: readonly HostInfo[]): HostId[] {
  const was = new Map(before.filter((h) => h.id && h.online && h.since).map((h) => [h.id, h.since]));
  return after.filter((h) => h.id && h.online && h.since && was.has(h.id) && was.get(h.id) !== h.since).map((h) => h.id as HostId);
}

/** V0.50: a host's profiles read again (after a provider changed). */
export function setProfiles(s: Store, host: HostId, profiles: Profile[]): Store {
  return withHost(s, host, (h) => ({ ...h, profiles }));
}

/** RFC 7396 JSON Merge Patch: objects merge key by key, null deletes, anything else replaces. */
function mergePatch(target: unknown, patch: unknown): unknown {
  if (!patch || typeof patch !== "object" || Array.isArray(patch)) return patch;
  const out: Record<string, unknown> = target && typeof target === "object" && !Array.isArray(target) ? { ...(target as Record<string, unknown>) } : {};
  for (const [k, v] of Object.entries(patch as Record<string, unknown>)) {
    if (v === null) delete out[k];
    else out[k] = mergePatch(out[k], v);
  }
  return out;
}

export interface ThreadPatch {
  id: string;
  /** Slice 2b: the host whose stream sent it (api.ts stamps it) */
  host: HostId;
  rev: number;
  base: number;
  patch: Record<string, unknown>;
}

/** SPEC 0.5 V0.38: apply a thread patch only on the copy it was made against; else ask for the whole thread. */
export function applyThreadPatch(s: Store, p: ThreadPatch): { store: Store; needFull: boolean } {
  const cur = s.hosts[p.host]?.threads[p.id];
  if (!cur || cur.rev !== p.base) return { store: s, needFull: true };
  const next = decodeThread(mergePatch(cur, p.patch), p.host);
  return { store: withHost(s, p.host, (h) => ({ ...h, threads: { ...h.threads, [p.id]: next } })), needFull: false };
}

/** V0.147: a stall from the stream, its host's newest. */
export function setStall(s: Store, host: HostId, raw: unknown): Store {
  const name = s.hostList.find((h) => h.id === host)?.name;
  const st = decodeStall(raw, name);
  return st ? withHost(s, host, (h) => ({ ...h, stall: st })) : s;
}

/** V0.merge-train: a host's trains from the stream (`{trains}`), replacing what it had. */
export function setTrains(s: Store, host: HostId, raw: unknown): Store {
  const name = s.hostList.find((h) => h.id === host)?.name;
  return withHost(s, host, (h) => ({ ...h, trains: decodeTrains(raw, name) }));
}

/** V0.goals-client: a host's goals from the stream (`{goals}`, the whole list), replacing what it had. A goal that did not
 *  change keeps its object, so its row is not drawn again. */
export function setGoals(s: Store, host: HostId, raw: unknown): Store {
  return withHost(s, host, (h) => {
    const had = new Map(h.goals.map((g) => [g.id, g]));
    const goals = decodeGoals(raw, host).map((g) => {
      const was = had.get(g.id);
      return was && JSON.stringify(was) === JSON.stringify(g) ? was : g;
    });
    return goals.length === h.goals.length && goals.every((g, i) => g === h.goals[i]) ? h : { ...h, goals };
  });
}

/** V0.39: a deploy progress from the stream, of the host it names (stampDeploy). */
export function setDeploy(s: Store, p: DeployProgress | null, host?: HostId): Store {
  const id = host ?? asHostId(p?.host);
  return id ? withHost(s, id, (h) => ({ ...h, deploy: p })) : s;
}

/** V0.171: the owner's host marks as the state or the "hostMarks" event sends them; anything else is left out. */
export function decodeHostMarks(raw: unknown): OwnerMarks {
  const out: OwnerMarks = {};
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return out;
  for (const [id, v] of Object.entries(raw as Record<string, unknown>)) {
    if (!v || typeof v !== "object") continue;
    const { icon, color, by, setup } = v as { icon?: unknown; color?: unknown; by?: { icon?: unknown; color?: unknown } | null; setup?: { thread?: unknown; at?: unknown; error?: unknown } | null };
    const m: OwnerMarks[string] = {};
    if (typeof icon === "string" && icon) m.icon = icon;
    if (typeof color === "string" && color) m.color = color;
    // V0.208: who set each field, and the host's last setup run.
    const who = (x: unknown) => (x === "owner" || x === "agent" ? x : undefined);
    const byIcon = who(by?.icon);
    const byColor = who(by?.color);
    if (byIcon || byColor) m.by = { ...(byIcon ? { icon: byIcon } : {}), ...(byColor ? { color: byColor } : {}) };
    if (setup && typeof setup.at === "string") m.setup = { at: setup.at, ...(typeof setup.thread === "string" ? { thread: setup.thread } : {}), ...(typeof setup.error === "string" && setup.error ? { error: setup.error } : {}) };
    if (m.icon || m.color || m.by || m.setup) out[id] = m;
  }
  return out;
}

/** V0.client-refs (decision 0031 2.5): a host's install id rotated from `was` to `now`: its state, the records in it
 *  (keyed by refs of the old id) and the timelines loaded for them move to the new id. The next state names them by it. */
export function moveHostInStore(s: Store, was: HostId, now: HostId): Store {
  const pre = `${was}/`;
  if (!was || !now || was === now) return s;
  const mv = (id: string) => (id.startsWith(pre) ? `${now}/${id.slice(pre.length)}` : id);
  const keys = <T,>(m: Record<string, T>, f: (v: T, k: string) => T = (v) => v): Record<string, T> => {
    let hit = false;
    const out: Record<string, T> = {};
    for (const [k, v] of Object.entries(m)) {
      const k2 = mv(k);
      if (k2 !== k) hit = true;
      out[k2] = k2 !== k ? f(v, k2) : v;
    }
    return hit ? out : m;
  };
  const old = s.hosts[was];
  let hosts = s.hosts;
  if (old) {
    const { [was]: _, ...rest } = s.hosts;
    const threads: Record<string, Thread> = {};
    for (const [k, t] of Object.entries(old.threads)) threads[mv(k)] = { ...t, id: mv(k), hostId: now };
    const projects = old.projects.map((p) => ({ ...p, ...(p.id ? { id: mv(p.id) } : {}), hostId: now }));
    const goals = old.goals.map((g) => ({
      ...g,
      id: mv(g.id),
      hostId: now,
      lead: mv(g.lead),
      threads: g.threads.map(mv),
      ...(g.projectId ? { projectId: mv(g.projectId) } : {}),
      points: g.points.map((p) => ({ ...p, threads: p.threads.map(mv), changes: p.changes.map((c) => ({ ...c, thread: mv(c.thread) })), ...(p.open ? { open: mv(p.open) } : {}) })),
    }));
    hosts = { ...rest, [now]: { ...(s.hosts[now] ?? emptyHost()), ...old, goals, threads: { ...s.hosts[now]?.threads, ...threads }, projects } } as Record<HostId, HostState>;
  }
  const events = keys(s.events, (evs, k) => evs.map((e) => ({ ...e, subject: k })));
  const resumeFrom = keys(s.resumeFrom);
  if (hosts === s.hosts && events === s.events && resumeFrom === s.resumeFrom) return s;
  return { ...s, hosts, events, resumeFrom };
}

/** A link names a record by the host's own id (`?open=t_12`, an old push tap, a stored selection): the ref of the one
 *  record that has it. An id that is already a ref, or that two hosts have, or that none has, comes back as it is
 *  (decision 0031 C12: a link without a host opens the one thread that has the id, and is refused when two have it). */
export function resolveRef<T extends { id?: string; rid?: string }>(records: readonly T[], id: string): string {
  if (!id || records.some((r) => r.id === id)) return id;
  const hit = records.filter((r) => r.rid === id);
  return hit.length === 1 ? (hit[0].id ?? id) : id;
}

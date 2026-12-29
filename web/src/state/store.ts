// Pure state store: reducer functions over the API DTOs. No I/O, no clock reads (time is passed in).
import type { LockState } from "../features/hosts/unlock.ts";
import { linkProjects, orderProjects } from "../features/projects/projects.ts";
import type { HostInfo } from "../features/hosts/hosts.ts";
import type { OwnerMarks } from "../features/hosts/host-mark.ts";
import type { DeployProgress } from "../features/hosts/deploy.ts";
import { decodeStall, type StallInfo } from "../features/thread/stall.ts";
import { decodeTrains, type TrainInfo } from "../features/changes/train.ts";
import { decodeCapabilities, decodeGoals, type Goal, type HostCapabilities } from "../features/goals/goal-decode.ts";
import { decodeProject, decodeState, decodeThread } from "../api/decode.ts";
import { asHostId, type HostId } from "./hostid.ts";
import type { Snapshot } from "../api/hostfeed.ts";

import type { ActionInfo, StateDTO } from "./types/state.ts";
import type { FyrEvent } from "./types/events.ts";
import type { Profile, Project, ProjectGroup, ProviderPolicy } from "./types/project.ts";
import type { Thread, ThreadDTO } from "./types/thread.ts";
import { decodeGroupProviders, decodeProjectGroups } from "../features/projects/project-groups.ts";
import { decodeLiveSlots, decodeStacks, type HostLiveSlot, type Stack } from "../features/projects/stacks.ts";


export type Conn = "connecting" | "live" | "offline";

/** Decision 0031 2.4, 2.6: the connection is the browser's link to Fyr, the same words through every front: the rail's
 *  foot and the phone's header (short) and their tooltips. Whether a host is reachable is its own line. */
export function connLabel(c: Conn): string {
  return c === "live" ? "Connected" : c === "offline" ? "Fyr offline" : "Connecting…";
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
  /** V0.workspace-stacks-try-ship: host-local owner-only stacks and active live slots */
  stacks: Stack[];
  liveSlots: HostLiveSlot[];
  /** Decision 0047: host-local group provider policies keyed by group id */
  groupProviders: Record<string, ProviderPolicy>;
  /** Decision 0054: optional host capabilities for mixed-version rolling upgrades */
  capabilities: HostCapabilities;
}

export function emptyHost(): HostState {
  return { threads: {}, projects: [], profiles: [], actions: [], deploy: null, stall: null, trains: [], goals: [], stacks: [], liveSlots: [], groupProviders: {}, capabilities: {} };
}

export interface Store {
  loaded: boolean;
  /** V0.owner-words: threads the hosts listed are still being read (sync.ts backfill) */
  filling: boolean;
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
  /** V0.passkey-unlock: when its unlock ends, whether it can unlock here, its window to set one up. V0.cached-lock-ask:
   *  undefined while the front has not said (the stored copy has no lock), which is not the same as "cannot unlock". */
  lock?: LockState;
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
  /** V0.workspace-stacks-try-ship: every host's stacks and active live slots */
  stacks: Stack[];
  liveSlots: HostLiveSlot[];
  /** Decision 0047: host-local group provider policies by host id -> group id */
  groupProvidersByHost: Record<string, Record<string, ProviderPolicy>>;
}

export function initialStore(): Store {
  return {
    loaded: false,
    filling: false,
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
  { parts: unknown[]; projects: View["projects"]; stalls: View["stalls"]; trains: View["trains"]; goals: View["goals"]; stacks: View["stacks"]; liveSlots: View["liveSlots"]; groupProvidersByHost: View["groupProvidersByHost"] }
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
  for (const [id, st] of hostStates(s)) parts.push(id, st.projects, st.stall, st.trains, st.goals, st.stacks, st.liveSlots, st.groupProviders);
  const prevLists = listsCache.get(s.hostList);
  const sameLists = !!prevLists && prevLists.parts.length === parts.length && prevLists.parts.every((x, i) => x === parts[i]);
  const projects = sameLists ? prevLists.projects : linkProjects(orderProjects(allRecords(s), s.projectOrder), s.hostList);
  const stalls = sameLists ? prevLists.stalls : hostStates(s).flatMap(([, st]) => (st.stall ? [st.stall] : []));
  const trains = sameLists ? prevLists.trains : hostStates(s).flatMap(([, st]) => st.trains ?? []);
  const goals = sameLists ? prevLists.goals : hostStates(s).flatMap(([, st]) => st.goals);
  const stacks = sameLists ? prevLists.stacks : hostStates(s).flatMap(([, st]) => st.stacks);
  const liveSlots = sameLists ? prevLists.liveSlots : hostStates(s).flatMap(([, st]) => st.liveSlots);
  const groupProvidersByHost = sameLists
    ? prevLists.groupProvidersByHost
    : Object.fromEntries(hostStates(s).map(([id, st]) => [id, st.groupProviders]));
  if (!sameLists) listsCache.set(s.hostList, { parts, projects, stalls, trains, goals, stacks, liveSlots, groupProvidersByHost });
  const v: View = { ...s, threads, projects, stalls, trains, goals, stacks, liveSlots, groupProvidersByHost };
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

/** V0.idle-cpu: the store and the inbox sorts (inbox-order.ts) compare by these times, so each update parsed the same few thousand ISO strings tens of
 *  thousands of times. They are kept parsed; the map starts over when it grows past what the threads hold. */
const parsed = new Map<string, number>();
export function ts(s: string | null | undefined): number {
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
    stacks: decodeStacks(raw.stacks, host),
    liveSlots: decodeLiveSlots(raw.liveSlots, host),
    groupProviders: decodeGroupProviders(raw.groupProviders),
    capabilities: decodeCapabilities(raw.capabilities),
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
    filling: snap.filling === true,
    clockOffset: ts(snap.now) ? ts(snap.now) - clientNow : s.clockOffset,
    user: snap.user ?? "",
    front: { id: snap.front?.id ?? "", name: snap.front?.name ?? "" },
    hostMarks: decodeHostMarks(snap.hostMarks),
    hostList: snap.hosts ?? [],
    hosts,
    projectOrder: snap.projectOrder ?? null,
    projectGroups: decodeProjectGroups(hostGroups),
    readOnly: snap.readOnly === true,
    lock: snap.lock,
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
      ...(st.stacks.length ? { stacks: st.stacks } : {}),
      ...(st.liveSlots.length ? { liveSlots: st.liveSlots } : {}),
      ...(Object.keys(st.groupProviders).length ? { groupProviders: st.groupProviders } : {}),
      ...(st.capabilities.workspaces ? { capabilities: st.capabilities } : {}),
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

/** V0.owner-words: a thread that is not here may still come: the first connection is being made, or the hosts' threads are
 *  still being read. Until then "not here anymore" and "no messages" would be claims nobody checked. */
export const stillLoading = (s: Pick<Store, "conn" | "filling">): boolean => s.conn === "connecting" || s.filling;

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

export function isAvailable(t: Thread | undefined, action: string): boolean {
  return !!t && !(action in t.unavailable);
}

export function unavailableReason(t: Thread | undefined, action: string): string | undefined {
  if (!t) return "No thread";
  return t.unavailable[action];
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

/** V0.workspace-stacks-try-ship: a host's stacks from the stream (`{stacks}`, the whole list). */
export function setStacks(s: Store, host: HostId, raw: unknown): Store {
  return withHost(s, host, (h) => {
    const had = new Map(h.stacks.map((x) => [x.id, x]));
    const stacks = decodeStacks(raw, host).map((x) => {
      const was = had.get(x.id);
      return was && JSON.stringify(was) === JSON.stringify(x) ? was : x;
    });
    return stacks.length === h.stacks.length && stacks.every((x, i) => x === h.stacks[i]) ? h : { ...h, stacks };
  });
}

/** V0.workspace-stacks-try-ship: a host's active live slots from the stream (`{liveSlots}`, the whole list). */
export function setLiveSlots(s: Store, host: HostId, raw: unknown): Store {
  return withHost(s, host, (h) => {
    const had = new Map(h.liveSlots.map((x) => [x.stackId, x]));
    const liveSlots = decodeLiveSlots(raw, host).map((x) => {
      const was = had.get(x.stackId);
      return was && JSON.stringify(was) === JSON.stringify(x) ? was : x;
    });
    return liveSlots.length === h.liveSlots.length && liveSlots.every((x, i) => x === h.liveSlots[i]) ? h : { ...h, liveSlots };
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
      lead: g.lead ? mv(g.lead) : "",
      projects: g.projects.map(mv),
      ...(g.stackId ? { stackId: mv(g.stackId) } : {}),
      ...(g.liveSlot ? { liveSlot: { ...g.liveSlot, stackId: mv(g.liveSlot.stackId), ...(g.liveSlot.heads ? { heads: Object.fromEntries(Object.entries(g.liveSlot.heads).map(([k, v]) => [mv(k), v])) } : {}) } } : {}),
      ...(g.tryRun?.heads ? { tryRun: { ...g.tryRun, heads: Object.fromEntries(Object.entries(g.tryRun.heads).map(([k, v]) => [mv(k), v])) } } : {}),
      ...(g.deps ? { deps: g.deps.map((d) => ({ from: { ...d.from, thread: mv(d.from.thread) }, after: { ...d.after, thread: mv(d.after.thread) } })) } : {}),
      threads: g.threads.map(mv),
      ...(g.projectId ? { projectId: mv(g.projectId) } : {}),
      points: g.points.map((p) => ({
        ...p,
        threads: p.threads.map(mv),
        changes: p.changes.map((c) => ({ ...c, thread: mv(c.thread) })),
        runs: p.runs.map((r) => ({ ...r, thread: mv(r.thread) })),
        ...(p.open ? { open: mv(p.open) } : {}),
      })),
    }));
    const stacks = old.stacks.map((st) => ({
      ...st,
      id: mv(st.id),
      hostId: now,
      projects: st.projects.map((sp) => ({ ...sp, projectId: mv(sp.projectId) })),
    }));
    const liveSlots = old.liveSlots.map((ls) => ({
      ...ls,
      stackId: mv(ls.stackId),
      workspaceId: mv(ls.workspaceId),
      hostId: now,
      ...(ls.heads ? { heads: Object.fromEntries(Object.entries(ls.heads).map(([k, v]) => [mv(k), v])) } : {}),
    }));
    hosts = { ...rest, [now]: { ...(s.hosts[now] ?? emptyHost()), ...old, goals, stacks, liveSlots, threads: { ...s.hosts[now]?.threads, ...threads }, projects } } as Record<HostId, HostState>;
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

// SSE stream lifecycle, liveness watchdog, reconnect backoff and front/host snapshot sync for the HTTP Api.

import { decodeHostMarks, type Conn, type ThreadPatch } from "../state/store.ts";
import type { DeployProgress } from "../features/hosts/deploy.ts";
import { syncHosts, type SyncReads } from "../state/sync.ts";
import type { IndexEntry } from "../state/hostsync.ts";
import type { FyrEvent } from "../state/types/events.ts";
import type { Profile, Project } from "../state/types/project.ts";
import type { StateDTO } from "../state/types/state.ts";
import type { ThreadDTO } from "../state/types/thread.ts";
import { decodeGroupProviders, decodeProjectGroups } from "../features/projects/project-groups.ts";
import { decodeHosts, type HostInfo } from "../features/hosts/hosts.ts";
import { frontPath, hostPath } from "./urls.ts";
import { decodeFront, hostOfFrame, reachabilityChanged, stampDeploy, stampEvent, stampGoals, stampLiveSlots, stampPatch, stampProject, stampStacks, stampThread, stampTrains, type FrontState, type Snapshot } from "./hostfeed.ts";
import { initialBuildWatch, observeBuildId } from "../features/hosts/buildid.ts";
import { reloadIfSignedOut } from "../features/hosts/signout.ts";
import { request, type RequestOptions } from "./fetch.ts";
import { decodeObject } from "./decode.ts";
import { reloadForNewBuild } from "../pwa/pwa.ts";
import type { ApiHandlers, Result } from "./contract.ts";

/** V0.stream-liveness: the stream pings every 15 s (stream.PingEvery); one silent this long is dead though the socket
 *  never said so (a laptop that slept, a phone that changed networks, a NAT that forgot the connection). */
export const STREAM_STALE_MS = 45_000;
/** How often the watchdog looks, while the page shows. */
const STALE_CHECK_MS = 5_000;
/** The longest wait between tries (also while the browser says it has no network: its `online` ends the wait). */
const BACKOFF_MAX_MS = 15_000;
const browserOffline = () => typeof navigator !== "undefined" && navigator.onLine === false;
const pageVisible = () => typeof document === "undefined" || document.visibilityState === "visible";

export interface StreamController {
  start(h: ApiHandlers): void;
  stop(): void;
  reconnect(): void;
  hostsNow(): HostInfo[];
  connState(): Conn;
  setConnState(c: Conn): void;
}

export function createStreamController(read: <T>(url: string, decode: (raw: unknown) => T, o?: RequestOptions) => Promise<Result<T>>): StreamController {
  let watch = initialBuildWatch();
  let handlers: ApiHandlers | null = null;
  let es: EventSource | null = null;
  let backoff = 500;
  let timer: ReturnType<typeof setTimeout> | null = null;
  let generation = 0;
  let loadSeq = 0;
  let conn: Conn = "connecting";
  /** When the stream last said anything (a frame or a ping), or opened; the watchdog reads it. */
  let lastHeard = 0;
  let watchdog: ReturnType<typeof setInterval> | null = null;
  const setConnState = (c: Conn) => {
    conn = c;
    handlers?.conn(c);
  };
  /** The front's hosts as last read or sent (a `hosts` frame): who a frame's host id is, and who is reachable. */
  let front: FrontState | null = null;
  const hostsNow = () => front?.hosts ?? [];

  const checkBuild = (buildId: unknown) => {
    const r = observeBuildId(watch, buildId);
    watch = r.watch;
    if (r.reload) reloadForNewBuild();
    return r.reload;
  };

  /** V0.157: the front's answer to /state, for signout.ts: its status and body. */
  const probeState = async (): Promise<{ status: number; body: unknown }> => {
    const r = await request(frontPath("/state"));
    return { status: r.status, body: r.json };
  };

  /** The two reads the sync makes of a host (sync.ts). */
  const syncReads: SyncReads = {
    index: (host) => read(hostPath(host, "/state?index=1"), decodeObject<StateDTO & { partial?: boolean; index?: IndexEntry[] }>),
    batch: async (host, ids) => {
      const r = await read(hostPath(host, `/state?only=threads&ids=${ids.map(encodeURIComponent).join(",")}`), decodeObject<Pick<StateDTO, "threads">>);
      return r.ok ? { threads: r.data.threads, partial: true } : null;
    },
  };

  /** The front's state, then every host's own, in parallel: the snapshot the store reads, one state per host
   *  (hostfeed.snapshotOf). A host whose state cannot be read is listed and has no records. Returns null if a newer
   *  connection (`generation`) or newer snapshot load (`loadSeq`) superseded this one while in flight. */
  const loadAll = async (gen: number): Promise<Snapshot | null> => {
    const seq = ++loadSeq;
    const current = () => gen === generation && seq === loadSeq;
    const r = await request(frontPath("/state"));
    if (!r.ok) {
      if (r.status === 401) void reloadIfSignedOut(probeState); // V0.157: a revoked device lands on the signed-out page
      throw new Error(`state ${r.status}`);
    }
    if (!current()) return null;
    const f = decodeFront(r.json);
    front = f;
    // V0.api-http-only: which threads to read follows from the device's copy; sync.ts decides and keeps it.
    const dto = await syncHosts(f, syncReads, {
      current,
      progress: (snap) => {
        if (current()) handlers?.state(snap);
      },
    });
    return current() ? dto : null;
  };

  const reload = async (gen: number) => {
    try {
      const dto = await loadAll(gen);
      if (!dto || gen !== generation) return;
      if (checkBuild(dto.buildId)) return;
      handlers?.state(dto);
      // If a `hosts` frame superseded `hello`'s loadAll while still connecting, finish promoting to live.
      if (conn === "connecting") {
        backoff = 500;
        setConnState("live");
      }
    } catch {
      if (gen === generation && conn === "connecting") retry();
      /* otherwise the next hello or frame tries again */
    }
  };

  const closeStream = () => {
    generation++; // invalidate any in-flight hello/reload snapshot for the closed stream
    es?.close();
    es = null;
    if (timer) clearTimeout(timer);
    timer = null;
  };

  const retry = () => {
    generation++; // invalidate any in-flight hello/reload snapshot for the closed stream
    es?.close();
    es = null;
    setConnState("offline");
    if (timer) clearTimeout(timer);
    // Jitter (±20 %) prevents synchronized retry bursts when multiple tabs wake together. A browser that says it has no
    // network waits the longest; its `online` event tries at once.
    const wait = browserOffline() ? BACKOFF_MAX_MS : Math.max(250, Math.round(backoff * (0.8 + Math.random() * 0.4)));
    backoff = Math.min(backoff * 2, BACKOFF_MAX_MS);
    timer = setTimeout(() => {
      timer = null;
      connect();
    }, wait);
  };

  const connect = () => {
    if (!handlers) return;
    const h = handlers;
    const gen = ++generation;
    setConnState("connecting");
    es = new EventSource(frontPath("/stream"));
    lastHeard = Date.now();
    es.addEventListener("ping", () => {
      if (gen === generation) lastHeard = Date.now();
    });
    const frame = <T,>(m: Event): T | null => {
      if (gen !== generation) return null;
      lastHeard = Date.now();
      try {
        return JSON.parse((m as MessageEvent).data) as T;
      } catch {
        return null; // ignore malformed
      }
    };
    // Subscribe first, then fetch the snapshots (so nothing is lost between them).
    es.addEventListener("hello", async (m) => {
      if (gen !== generation) return;
      const hello = frame<{ now?: string; buildId?: string }>(m) ?? {};
      if (checkBuild(hello.buildId)) return;
      try {
        const dto = await loadAll(gen);
        if (!dto || gen !== generation) return;
        if (checkBuild(dto.buildId)) return;
        backoff = 500;
        h.state(dto);
        setConnState("live");
      } catch {
        if (gen === generation) retry();
      }
    });
    es.addEventListener("project", (m) => {
      const p = frame<Project & { host?: string; deleted?: boolean }>(m);
      const host = p && hostOfFrame(hostsNow(), p);
      if (p && host) h.project?.({ ...stampProject(p, host), ...(p.deleted ? { deleted: true } : {}) } as Project);
    });
    es.addEventListener("projectOrder", (m) => {
      const ids = frame<{ ids?: unknown }>(m)?.ids;
      if (Array.isArray(ids)) h.projectOrder?.(ids.filter((x): x is string => typeof x === "string"));
    });
    es.addEventListener("projectGroups", (m) => {
      const groups = frame<{ groups?: unknown }>(m)?.groups;
      if (Array.isArray(groups)) h.projectGroups?.(decodeProjectGroups(groups));
    });
    es.addEventListener("groupProviders", (m) => {
      const raw = frame<{ host?: string; groupProviders?: unknown }>(m);
      const host = raw && hostOfFrame(hostsNow(), raw);
      if (raw && host) h.groupProviders?.(host.id, decodeGroupProviders(raw.groupProviders));
    });
    // V0.front-live-copy: a host's providers changed since the front last sent them.
    es.addEventListener("profiles", (m) => {
      const raw = frame<{ host?: string; profiles?: unknown }>(m);
      const host = raw && hostOfFrame(hostsNow(), raw);
      if (raw && host && Array.isArray(raw.profiles)) h.profiles?.(host.id, raw.profiles as Profile[]);
    });
    es.addEventListener("hosts", (m) => {
      const raw = frame<{ hosts?: unknown }>(m);
      if (!raw) return;
      const hs = decodeHosts(raw.hosts);
      const changed = reachabilityChanged(hostsNow(), hs);
      if (front) front = { ...front, hosts: hs };
      h.hosts?.(hs);
      if (changed) void reload(gen); // a host went away or came back: its threads' stamps and records
    });
    es.addEventListener("hostMarks", (m) => {
      const raw = frame<{ marks?: unknown }>(m);
      if (raw) h.hostMarks?.(decodeHostMarks(raw.marks));
    });
    es.addEventListener("stall", (m) => {
      const s = frame<{ host?: string }>(m);
      const host = s && hostOfFrame(hostsNow(), s);
      if (s && host) h.stall?.(host.id, { ...s, host: host.name });
    });
    es.addEventListener("trains", (m) => {
      const t = frame<{ host?: string }>(m);
      const host = t && hostOfFrame(hostsNow(), t);
      if (t && host) h.trains?.(host.id, stampTrains(t, host.id));
    });
    es.addEventListener("goals", (m) => {
      const g = frame<{ host?: string }>(m);
      const host = g && hostOfFrame(hostsNow(), g);
      if (g && host) h.goals?.(host.id, stampGoals(g, host.id));
    });
    es.addEventListener("stacks", (m) => {
      const s = frame<{ host?: string }>(m);
      const host = s && hostOfFrame(hostsNow(), s);
      if (s && host) h.stacks?.(host.id, stampStacks(s, host.id));
    });
    es.addEventListener("liveSlots", (m) => {
      const l = frame<{ host?: string }>(m);
      const host = l && hostOfFrame(hostsNow(), l);
      if (l && host) h.liveSlots?.(host.id, stampLiveSlots(l, host.id));
    });
    es.addEventListener("deploy", (m) => {
      // Each host's update goes to that host's state; the banner reads the one of the host the front runs in (store.ts).
      const d = frame<DeployProgress & { host?: string }>(m);
      const host = d && hostOfFrame(hostsNow(), d);
      if (d && host) h.deploy?.(stampDeploy(d, host.id));
    });
    es.addEventListener("thread.patch", (m) => {
      const p = frame<ThreadPatch & { host?: string }>(m);
      const host = p && hostOfFrame(hostsNow(), p);
      if (p && host) h.threadPatch?.(stampPatch(p, host.id));
    });
    es.addEventListener("thread", (m) => {
      const t = frame<ThreadDTO>(m);
      const host = t && hostOfFrame(hostsNow(), t);
      if (t && host) h.thread(stampThread(t, host));
    });
    es.addEventListener("event", (m) => {
      const e = frame<FyrEvent & { host?: string }>(m);
      const host = e && hostOfFrame(hostsNow(), e);
      if (e && host) h.event(stampEvent(e, host.id));
    });
    es.onerror = () => {
      if (gen === generation) {
        void reloadIfSignedOut(probeState); // V0.157: a revoked device lands on the signed-out page
        retry();
      }
    };
  };

  const reconnectNow = (force = false) => {
    if (!handlers) return;
    if (!force && conn === "live" && es) return;
    closeStream();
    backoff = 500;
    connect();
  };

  const onPageHide = () => closeStream();
  const onPageShow = (e: Event) => {
    if (!(e as PageTransitionEvent).persisted || es || !handlers) return;
    backoff = 500; // the page was away, not failing: the wait of the failures before it does not apply
    connect();
  };
  /** V0.stream-liveness: a stream that has said nothing for STREAM_STALE_MS is dead though no error came; a new one
   *  opens at once. Only while the page shows: a hidden page's timers are throttled and its frames may wait in a queue,
   *  and it is looked at again when it shows. */
  const checkStale = () => {
    if (!handlers || !es || !pageVisible()) return;
    if (Date.now() - lastHeard > STREAM_STALE_MS) reconnectNow(true);
  };
  const onOnline = () => reconnectNow(false);
  // The browser lost its network: say so now rather than after a socket times out, and wait for `online`.
  const onOffline = () => {
    if (handlers) retry();
  };
  // Back to the foreground (or out of a freeze): a stream that is down tries at once, one that looks up is checked.
  const onVisibilityChange = () => {
    if (!pageVisible()) return;
    if (conn === "live" && es) checkStale();
    else reconnectNow(false);
  };

  return {
    start(h) {
      handlers = h;
      connect();
      // A page the browser keeps in its back/forward cache would keep its stream open, and a browser has six connections
      // per origin over HTTP/1.1 (decision 0031 2.4): a few pages left that way and the next one cannot connect. The
      // stream closes when the page is hidden for good and opens again if the page comes back.
      if (typeof window !== "undefined") {
        window.addEventListener("pagehide", onPageHide);
        window.addEventListener("pageshow", onPageShow);
        window.addEventListener("online", onOnline);
        window.addEventListener("offline", onOffline);
      }
      if (typeof document !== "undefined") {
        document.addEventListener("visibilitychange", onVisibilityChange);
        document.addEventListener("resume", onVisibilityChange); // Page Lifecycle: a frozen tab thawed
      }
      watchdog = setInterval(checkStale, STALE_CHECK_MS);
    },
    stop() {
      handlers = null;
      closeStream(); // increments generation so any stream or snapshot in flight is stale
      if (typeof window !== "undefined") {
        window.removeEventListener("pagehide", onPageHide);
        window.removeEventListener("pageshow", onPageShow);
        window.removeEventListener("online", onOnline);
        window.removeEventListener("offline", onOffline);
      }
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", onVisibilityChange);
        document.removeEventListener("resume", onVisibilityChange);
      }
      if (watchdog) clearInterval(watchdog);
      watchdog = null;
    },
    reconnect() {
      reconnectNow(true);
    },
    hostsNow,
    connState: () => conn,
    setConnState,
  };
}

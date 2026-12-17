// The only module that talks HTTP and SSE to fyrd (docs/API-v0.md). With ?mock=1 it serves fixtures instead,
// from a chunk loaded only then (#42: the fixtures stay out of the production bundle).
//
// One contract (V0.api-contract): no method of the Api rejects, whatever the host or the network does.
// - A read whose caller shows why it failed answers `Result<T>`: `{ ok: true, data }` (with `readAt` when an offline
//   host's last copy answers) or `{ ok: false, error }`, the reason in words a screen can show.
// - A read whose caller has nothing to show for a failure answers its empty value, as documented on it: `null` for one
//   record (thread, fullEvent, pushStatus, boardVisit), `[]` for a list over the hosts (profiles, quota, load).
// - A command, a write and an upload answer `{ ok, error }` (CommandReply, PushReply, UploadResult, the mutations).
// A caller therefore needs no catch for an Api call; the mock Api (mock/mock-api.ts) keeps the same contract.

import type { PushHidden } from "./hidden.ts";
import type { PushPrefs } from "./push.ts";
import { decodeHostMarks } from "./store.ts";
import type { OwnerMarks } from "./host-mark.ts";
import { isTransient, sendWithRetry } from "./retry.ts";
import type { DeployProgress } from "./deploy.ts";
import { syncHosts, type Batch, type SyncReads } from "./sync.ts";
import type { IndexEntry } from "./hostsync.ts";
import type { Conn, ThreadPatch } from "./store.ts";
import type { CommandReply, FsDir, FsListing, FyrEvent, Profile, Project, ProjectGroup, ProviderPolicy, StateDTO, ThreadDTO } from "./types.ts";
import { decodeGroupProviders, decodeProjectGroups } from "./project-groups.ts";
import { attachmentUrl, type UploadReply } from "./attach.ts";
import { previewUrl } from "./previews.ts";
import type { FileStat } from "./filelinks.ts";
import { decodeHosts, type HostInfo } from "./hosts.ts";
import { forwardOpenPath, frontPath, hostPath, hostUrl } from "./urls.ts";
import { addressable, bare, decodeFront, hostOfFrame, reachabilityChanged, ref, stampDeploy, stampEvent, stampLoad, stampPatch, stampProject, stampSlots, stampThread, stampTrains, unrefDeep, type FrontState, type Snapshot } from "./hostfeed.ts";
import type { HostId } from "./hostid.ts";
import { initialBuildWatch, observeBuildId } from "./buildid.ts";
import type { Quota } from "./quota.ts";
import { decodeOverhead, decodeUsage, decodeUsageQuota, usageSearch, type HostOverhead, type HostUsage, type HostUsageQuota, type UsageQuery } from "./usage.ts";
import type { HostLoad } from "./host-load.ts";
import { decodeThreadLoad, type ThreadLoadReply } from "./thread-load.ts";
import type { FoundDTO, ProviderDTO } from "./providers.ts";
import type { AutoDeploySetting, AutoMergeRepo } from "./automerge.ts";
import type { UpdatesView } from "./updates.ts";
import type { SetupReport } from "./setup.ts";
import type { AuthState } from "./devices.ts";
import type { PeerState } from "./peers.ts";
import { reloadIfSignedOut } from "./signout.ts";
import { request, requestText, replyError, upload, type Reply, type RequestOptions } from "./http.ts";
import { arr, obj, decodeCommands, decodeDirs, decodeFileStats, decodeFsListing, decodeHits, decodeAuthState, decodeObject, decodePeerState, decodePrReply, decodeProviders, decodeSetup, decodeSystemAgents, decodeThread, decodeUpdates } from "./decode.ts";
import type { SystemAgentsView } from "./system-agents.ts";
import { decodeChanges, decodeFilePatch, type ChangesDTO, type FilePatchDTO } from "./changes.ts";
import type { PrReply } from "./pr.ts";
import { reloadForNewBuild } from "./pwa.ts";
import type { SlashCommand } from "./slash.ts";
import { parsePlan, type HandoverPlan } from "./handover.ts";

interface ApiHandlers {
  /** Slice 2b: the front's state and each host's own, by install id */
  state(snap: Snapshot): void;
  thread(t: ThreadDTO): void;
  /** V0.39: where an update of Fyr is, on the host it names (`p.host`) */
  deploy?(p: DeployProgress): void;
  /** V0.147: a host's stall */
  stall?(host: HostId, raw: unknown): void;
  /** V0.merge-train: a host's merge trains moved */
  trains?(host: HostId, raw: unknown): void;
  /** V0.38: a merge patch against the thread copy with rev === base */
  threadPatch?(p: ThreadPatch): void;
  /** a project made or changed (V0.23); optional for older callers */
  project?(p: Project): void;
  /** V0.121: the owner's project order changed (the front's own event) */
  projectOrder?(ids: string[]): void;
  /** Decision 0047: replicated project groups changed (the front's own event) */
  projectGroups?(gs: ProjectGroup[]): void;
  /** Decision 0047: a host's host-local group provider policies changed */
  groupProviders?(host: HostId, gp: Record<string, ProviderPolicy>): void;
  /** V0.124: the front's hosts changed (state, id); the front's own event */
  hosts?(hs: HostInfo[]): void;
  /** V0.171: the owner's host marks changed (by install id) */
  hostMarks?(m: OwnerMarks): void;
  event(e: FyrEvent): void;
  conn(c: Conn): void;
}

export interface Api {
  readonly mock: boolean;
  /** the device may keep this host's events and state (a mock scenario's fixtures are not kept) */
  readonly cache: boolean;
  /** the host takes this device's push settings (hidden list, preferences) */
  readonly pushes: boolean;
  start(h: ApiHandlers): void;
  /** Close the stream and drop the page listeners `start` added (the App's effect cleanup). */
  stop(): void;
  /** Drop any backoff wait and open a fresh stream immediately. */
  reconnect?(): void;
  /** A host's command (decision 0031: the host is named in the path, never in `args`). `host` is its install id. */
  command(host: HostId, action: string, threadId?: string, args?: Record<string, unknown>): Promise<CommandReply>;
  /** The front's own commands (front.projectOrder {ids}, front.hostOrder {ids}, front.hostId {host}, front.hostMark). */
  frontCommand(action: string, args?: Record<string, unknown>): Promise<CommandReply>;
  events(host: HostId, threadId: string, after?: number, limit?: number): Promise<Result<FyrEvent[]>>;
  /** The newest `limit` events older than `before`, to page back. */
  eventsBefore(host: HostId, threadId: string, before: number, limit?: number): Promise<Result<FyrEvent[]>>;
  /** V0.38: one thread whole, when a patch does not fit the copy we have. Never rejects: null when it cannot be read. */
  thread(host: HostId, threadId: string): Promise<ThreadDTO | null>;
  /** V0.38: one event whole (the stream and the list cut large tool output). Never rejects: null when it cannot be read. */
  fullEvent(host: HostId, threadId: string, seq: number): Promise<FyrEvent | null>;
  /** Web Push (SPEC V0.15): the front's VAPID public key, base64url. */
  pushKey(): Promise<Result<string>>;
  pushSubscribe(subscription: PushSubscriptionJSON, device: string): Promise<PushReply>;
  pushUnsubscribe(endpoint: string): Promise<PushReply>;
  /** V0.207: what this device hides, so the front leaves it out of those pushes */
  pushHidden(endpoint: string, hidden: PushHidden): Promise<PushReply>;
  /** V0.notification-polish: what this device wants to be told about */
  pushPrefs(endpoint: string, prefs: PushPrefs): Promise<PushReply>;
  /** to the device behind `endpoint`; to every device without one */
  pushTest(endpoint?: string): Promise<PushReply>;
  /** Whether the front still has this subscription; null when it could not be asked. */
  pushStatus(endpoint: string): Promise<boolean | null>;
  /** Tell the front which thread of which host this device shows (V0.20); null for none. */
  presence(open: { host: HostId; threadId: string } | null, device: string): Promise<void>;
  /** Attachments (SPEC V0.18): upload one file to a host (the thread's, or the one a new thread starts on); progress
   *  as bytes sent. */
  uploadAttachment(host: HostId, file: File, onProgress: (loaded: number, total: number) => void, signal?: AbortSignal): Promise<UploadResult>;
  attachmentUrl(host: HostId | undefined, id: string): string;
  /** V0.116: the owner's image for a project's icon (PNG, JPEG or GIF, at most 2 MB), sent to the project's host. */
  uploadProjectIcon(host: HostId, projectId: string, file: Blob): Promise<{ ok: boolean; error?: string }>;
  /** An HTML preview (V0.19), for a sandboxed iframe; from the thread's host (V0.54). */
  previewUrl(host: HostId | undefined, id: string): string;
  /** The Changes tab (V0.25): the branch diff of the thread's folder. */
  changes(host: HostId, threadId: string): Promise<Result<ChangesDTO>>;
  /** V0.thread-load-header: the thread's last ten minutes of CPU and memory, and with procs the processes in its cgroup. */
  threadLoad(host: HostId, threadId: string, procs?: boolean): Promise<Result<ThreadLoadReply>>;
  /** One file's unified diff (V0.25). */
  filePatch(host: HostId, threadId: string, path: string, since?: string): Promise<Result<FilePatchDTO>>;
  /** V0.message-links-files: which of `paths` (as a message writes them) are files of the thread's folders on its
   *  host; a path that is not one is left out. At most 64 paths a call. */
  fileStat(host: HostId, threadId: string, paths: string[]): Promise<Result<FileStat[]>>;
  /** A text file's content, for the file viewer. */
  fileText(host: HostId, threadId: string, path: string, signal?: AbortSignal): Promise<Result<string>>;
  /** Where one of those files is read from (an image's src, a download). */
  fileUrl(host: HostId | undefined, threadId: string, path: string): string;
  /** V0.forwarded-ports: the address that opens a server on the thread's host (`http://localhost:<port><rest>` in a
   *  message) from wherever the owner reads. */
  forwardUrl(host: HostId, threadId: string, port: number, rest: string): string;
  /** The PR tab (V0.43): the thread's PR as the host reads it; fresh skips the host's 30 s cache. */
  prDetail(host: HostId, threadId: string, fresh?: boolean, prUrl?: string): Promise<PrReply>;
  /** V0.ai-search: the host's threads among `ids` (its own ids) that fit the owner's words, best first. */
  searchThreads(host: HostId, query: string, ids: string[], signal?: AbortSignal): Promise<Result<SearchHit[]>>;
  /** The host folder picker (V0.42); every path stays inside the owner's home folder. */
  fsList(host: HostId, path: string): Promise<Result<FsListing>>;
  fsRecent(host: HostId): Promise<Result<FsDir[]>>;
  fsRepos(host: HostId): Promise<Result<FsDir[]>>;
  /** Makes parent/name and answers its path. */
  fsMkdir(host: HostId, parent: string, name: string): Promise<Result<string>>;
  /** V0.44: each profile's provider quota over the hosts that are online, one read per host; [] when none can say. */
  quota(): Promise<Quota[]>;
  /** V0.usage-page: each online host's token sums for the query, stamped with its host; a host that fails is left
   *  out and named in failed. Optional: a front without it shows no Usage page. */
  usage?(q: UsageQuery, only?: Record<string, Record<string, string>>): Promise<{ hosts: HostUsage[]; failed: string[] }>;
  /** V0.usage-overhead: each online host's overhead inside the turns of the query (its group is not sent). */
  usageOverhead?(q: UsageQuery, only?: Record<string, Record<string, string>>): Promise<{ hosts: HostOverhead[]; failed: string[] }>;
  /** V0.usage-quota: each online host's account quota windows, pacing and calibrated tokens-per-quota estimates. */
  usageQuota?(): Promise<{ hosts: HostUsageQuota[]; failed: string[] }>;
  /** V0.80: each host's load and its threads' CPU, one read per host; [] when no host can say. */
  load(): Promise<HostLoad[]>;
  // V0.127: the per-host settings reads. An offline host answers what the front last read from it, with when (readAt).
  /** V0.50: Settings → Providers; never a key, only whether one is set. */
  providers(host: HostId): Promise<Result<ProviderDTO[]>>;
  /** V0.50: logins, endpoints and keys found on the host. */
  providersFound(host: HostId): Promise<Result<FoundDTO[]>>;
  /** V0.102: the repos Fyr knows and whether each merges agents' merge asks with no press. */
  autoMerge(host: HostId): Promise<Result<AutoMergeRepo[]>>;
  /** V0.111: whether Fyr approves agents' deploy asks of merged code with no press. */
  autoDeploy(host: HostId): Promise<Result<AutoDeploySetting>>;
  /** V0.126 (#151): the update record and whether a local build pauses auto-update. */
  updates(host: HostId): Promise<Result<UpdatesView>>;
  /** Decision 0037: the host's setup wizard checks derived from real host state. */
  setup?(host: HostId): Promise<Result<SetupReport>>;
  /** V0.157: Settings → Sign-in: the signed-in devices, the ones that wait, the browser way in's mode. */
  authState(): Promise<Result<AuthState>>;
  /** V0.157: approve (code or id), deny, revoke, add (a one-time link and its QR code), mode (browser way in). */
  authAct(action: "approve" | "deny" | "revoke" | "add" | "mode", body: Record<string, unknown>): Promise<{ ok: boolean; error?: string } & Record<string, unknown>>;
  /** V0.159: Settings → Hosts: the paired installs, the nodes that are not, the open invite. */
  peerState(): Promise<Result<PeerState>>;
  /** V0.159: invite (open one here: a code, a QR image, a link) or join (an invite from another install); #259: ignore {id, on} a found install. */
  peerAct(action: "invite" | "join" | "remove" | "ignore", body: Record<string, unknown>): Promise<{ ok: boolean; error?: string } & Record<string, unknown>>;
  /** V0.115: the system agents setting of a host */
  systemAgents(host: HostId): Promise<Result<SystemAgentsView>>;
  /** V0.50: a host's current profiles (after a provider changed). Never rejects: none when they cannot be read. */
  profiles(host: HostId): Promise<Profile[]>;
  /** V0.79: the agent's commands and skills for a thread, or for a provider and folder (New thread). */
  commands(source: CommandSource): Promise<Result<SlashCommand[]>>;
  /** V0.45, V0.trans-host-handover: which rung a handover would use and the source checkout's git summary. */
  handoverPlan?(host: HostId, threadId: string, profile?: string): Promise<Result<HandoverPlan>>;
  /** V0.98 (3): opening the Changes board is a visit; each host keeps the owner's boardSeenAt and returns the one
   *  before (slice 2b: the board marks a card against its own host's time; until then the first host's is returned). */
  boardVisit?(): Promise<string | null>;
}

/** Whose commands: a thread's, or the newest of a provider and folder on a host (V0.79). */
export type CommandSource = { host: HostId; threadId: string } | { host: HostId; cwd: string; profile: string };

/** What a read answers (the contract at the top). `readAt` (V0.127) is set when the host is offline and this is what
 *  the front last read from it. */
export type Result<T> = { ok: true; data: T; readAt?: string } | { ok: false; error: string };

/** What a call that could not reach the host answers. */
export const UNREACHABLE = "Fyr is not reachable";

/** A failed Result, for any T. */
export const failed = (error: string): { ok: false; error: string } => ({ ok: false, error });

/** A request whose reply `decode` turns into the type the screen reads: it gets whatever the host sent (an empty or
 *  unparsable body, a literal null). A refusal answers the host's error; a network failure, a timeout or the caller's
 *  cancel answers UNREACHABLE; a body the decoder refuses (it throws) answers the decoder's message. */
async function read<T>(url: string, decode: (raw: unknown) => T, o?: RequestOptions): Promise<Result<T>> {
  let reply: Reply;
  try {
    reply = await request(url, o);
  } catch {
    return failed(UNREACHABLE);
  }
  if (!reply.ok) return failed(replyError(reply));
  let data: T;
  try {
    data = decode(reply.json);
  } catch (e) {
    return failed(e instanceof Error ? e.message : String(e));
  }
  const at = reply.headers.get("X-Fyr-Read-At");
  return at ? { ok: true, data, readAt: at } : { ok: true, data };
}

/** V0.ai-search: a thread the model picked (the host's own id) and what in it fits. */
export interface SearchHit {
  id: string;
  why?: string;
}

export type UploadResult = { ok: true; reply: UploadReply } | { ok: false; status: number | null; error?: string };

export interface PushReply {
  ok: boolean;
  /** the test: how many devices the push service took it for */
  delivered?: number;
  error?: string;
}

export function newCommandId(): string {
  const c = globalThis.crypto;
  if (c && typeof c.randomUUID === "function") return c.randomUUID();
  return `c-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

/** The mock scenario of `?mock=…`, or null for the real host. */
function mockScenario(search: string): string | null {
  const m = /[?&]mock=([^&]*)/.exec(search);
  if (!m || m[1] === "0" || m[1] === "") return null;
  return decodeURIComponent(m[1]);
}

/** V0.deploy-done-hold: `?mock=…&okhold=1` keeps a success on the update status until the page is left, so the layout
 *  check measures it at its own pace instead of racing its few seconds. Only the mock; read once at load (the phone
 *  app rewrites the URL when it starts). */
export const MOCK_OK_HOLD = typeof location !== "undefined" && !!mockScenario(location.search) && new URLSearchParams(location.search).get("okhold") === "1";

export async function createApi(search: string = location.search): Promise<Api> {
  const scenario = mockScenario(search);
  return scenario ? (await import("./mock/mock-api.ts")).createMockApi(scenario) : createHttpApi();
}

/** A command may run git or start a worktree before it answers; its tries are bounded by this, each. */
const COMMAND_TIMEOUT_MS = 60_000;
/** The AI search reads threads with a model before it answers. */
const SEARCH_TIMEOUT_MS = 120_000;

/** V0.stream-liveness: the stream pings every 15 s (stream.PingEvery); one silent this long is dead though the socket
 *  never said so (a laptop that slept, a phone that changed networks, a NAT that forgot the connection). */
export const STREAM_STALE_MS = 45_000;
/** How often the watchdog looks, while the page shows. */
const STALE_CHECK_MS = 5_000;
/** The longest wait between tries (also while the browser says it has no network: its `online` ends the wait). */
const BACKOFF_MAX_MS = 15_000;
const browserOffline = () => typeof navigator !== "undefined" && navigator.onLine === false;
const pageVisible = () => typeof document === "undefined" || document.visibilityState === "visible";

const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);

function createHttpApi(): Api {
  let watch = initialBuildWatch();
  let handlers: ApiHandlers | null = null;
  let es: EventSource | null = null;
  let backoff = 500;
  let timer: ReturnType<typeof setTimeout> | null = null;
  let generation = 0;
  let loadSeq = 0;
  let connState: Conn = "connecting";
  /** When the stream last said anything (a frame or a ping), or opened; the watchdog reads it. */
  let lastHeard = 0;
  let watchdog: ReturnType<typeof setInterval> | null = null;
  const setConnState = (c: Conn) => {
    connState = c;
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

  /** The two reads the sync makes of a host (sync.ts). */
  const syncReads: SyncReads = {
    index: (host) => read(hostPath(host, "/state?index=1"), decodeObject<StateDTO & { partial?: boolean; index?: IndexEntry[] }>),
    batch: async (host, ids) => {
      const r = await read(hostPath(host, `/state?ids=${ids.map(encodeURIComponent).join(",")}`), decodeObject<StateDTO & { partial?: boolean }>);
      return r.ok ? ({ ...r.data, partial: true } as Batch) : null;
    },
  };

  const reload = async (gen: number) => {
    try {
      const dto = await loadAll(gen);
      if (!dto || gen !== generation) return;
      if (checkBuild(dto.buildId)) return;
      handlers?.state(dto);
      // If a `hosts` frame superseded `hello`'s loadAll while still connecting, finish promoting to live.
      if (connState === "connecting") {
        backoff = 500;
        setConnState("live");
      }
    } catch {
      if (gen === generation && connState === "connecting") retry();
      /* otherwise the next hello or frame tries again */
    }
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

  const reconnectNow = (force = false) => {
    if (!handlers) return;
    if (!force && connState === "live" && es) return;
    closeStream();
    backoff = 500;
    connect();
  };

  const postJson = async (path: string, body: unknown): Promise<PushReply> => {
    try {
      const r = await request(path, { method: "POST", body });
      const j = obj(r.json) as Partial<PushReply>;
      return r.ok ? { ok: j.ok !== false, error: j.error, delivered: j.delivered } : { ok: false, error: replyError(r) };
    } catch {
      return failed(UNREACHABLE);
    }
  };

  const closeStream = () => {
    generation++; // invalidate any in-flight hello/reload snapshot for the closed stream
    es?.close();
    es = null;
    if (timer) clearTimeout(timer);
    timer = null;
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
    if (connState === "live" && es) checkStale();
    else reconnectNow(false);
  };

  const post = async (path: string, action: string, threadId: string | undefined, args: Record<string, unknown> | undefined): Promise<CommandReply> => {
    // One commandId for every try: the host applies it once (I7), so a restart during a deploy is ridden out
    // (SPEC 0.5 V0.13).
    const body = { commandId: newCommandId(), action, threadId, args: args ?? {} };
    let reply: CommandReply = failed(UNREACHABLE);
    const { gaveUp } = await sendWithRetry(
      async () => {
        try {
          const r = await request(path, { method: "POST", body, timeoutMs: COMMAND_TIMEOUT_MS });
          if (isTransient(r.status)) return r.status;
          reply = r.json && typeof r.json === "object" ? (r.json as CommandReply) : { ok: false, error: `HTTP ${r.status}` };
          if (!r.ok && reply.ok !== false) reply = { ok: false, error: `HTTP ${r.status}` };
          return r.status;
        } catch {
          return null;
        }
      },
      undefined,
      () => {
        if (connState !== "offline") setConnState("connecting");
      },
    );
    return gaveUp ? { ok: false, error: "Fyr is restarting or not reachable; try again in a moment" } : reply;
  };

  const eachOne = async <T,>(host: HostId, path: string): Promise<T[]> => {
    try {
      const r = await request(hostPath(host, path));
      return r.ok ? arr<T>(r.json) : [];
    } catch {
      return [];
    }
  };

  /** A page of a thread's events; an answer without events is an empty page. */
  const readEvents = (host: HostId, threadId: string, query: string): Promise<Result<FyrEvent[]>> =>
    read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/events?${query}`), (j) => arr<FyrEvent>(obj(j).events).filter(isRecord).map((e) => stampEvent(e, host)));

  const mutate = async (path: string, body: unknown): Promise<{ ok: boolean; error?: string } & Record<string, unknown>> => {
    try {
      const r = await request(path, { method: "POST", body });
      const j = obj(r.json) as { ok?: boolean; error?: string } & Record<string, unknown>;
      return r.ok && j.ok !== false ? { ...j, ok: true } : { ...j, ok: false, error: replyError(r) };
    } catch {
      return failed(UNREACHABLE);
    }
  };

  return {
    mock: false,
    cache: true,
    pushes: true,
    fsList: (host, path) =>
      read(hostPath(host, `/fs/list?path=${encodeURIComponent(path)}`), (j) => decodeFsListing(j, path)),
    fsRecent: (host) => read(hostPath(host, "/fs/recent"), decodeDirs),
    fsRepos: (host) => read(hostPath(host, "/fs/repos"), decodeDirs),
    fsMkdir: (host, parent, name) =>
      read(
        hostPath(host, "/fs/mkdir"),
        (j) => {
          const path = obj(j).path;
          if (typeof path !== "string" || !path) throw new Error("The host did not say which folder it made");
          return path;
        },
        { method: "POST", body: { parent, name } },
      ),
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
    async command(host, action, threadId, args) {
      // The host knows its own ids: the refs of its records go out bare, and the ids in the reply come back as refs.
      const r = await post(hostPath(host, "/command"), action, threadId ? bare(host, threadId) : threadId, unrefDeep(host, args));
      if (!r.ok) return r;
      return {
        ...r,
        ...(r.threadId ? { threadId: ref(host, r.threadId) } : {}),
        ...(r.result && typeof r.result.id === "string" && action.startsWith("project.") ? { result: { ...r.result, id: ref(host, r.result.id) } } : {}),
        ...(r.result && action === "host.slotOrder" && Array.isArray((r.result as { waiting?: unknown }).waiting) ? { result: stampSlots(r.result as never, host) as never } : {}),
      };
    },
    frontCommand: (action, args) => post(frontPath("/command"), action, undefined, args),
    events: (host, threadId, after = 0, limit = 400) => readEvents(host, threadId, `after=${after}&limit=${limit}`),
    async thread(host, threadId) {
      try {
        const r = await request(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}`));
        if (!r.ok) return null;
        const t = decodeThread(r.json, host);
        if (!t.id) return null; // not a thread
        const info = addressable(hostsNow()).find((x) => x.id === host);
        return info ? stampThread(t, info) : t;
      } catch {
        return null;
      }
    },
    async fullEvent(host, threadId, seq) {
      try {
        const r = await request(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/events/${seq}`));
        return r.ok && isRecord(r.json) ? stampEvent(r.json as unknown as FyrEvent, host) : null;
      } catch {
        return null;
      }
    },
    eventsBefore: (host, threadId, before, limit = 400) => readEvents(host, threadId, `before=${before}&limit=${limit}`),
    pushKey: () =>
      read(frontPath("/push/key"), (j) => {
        const key = obj(j).publicKey;
        if (typeof key !== "string" || !key) throw new Error("The host sent no push key");
        return key;
      }),
    pushSubscribe(subscription, device) {
      return postJson(frontPath("/push/subscribe"), { subscription, device });
    },
    pushUnsubscribe(endpoint) {
      return postJson(frontPath("/push/unsubscribe"), { endpoint });
    },
    pushHidden(endpoint, hidden) {
      return postJson(frontPath("/push/hidden"), { endpoint, ...hidden });
    },
    pushPrefs(endpoint, prefs) {
      return postJson(frontPath("/push/prefs"), { endpoint, ...prefs });
    },
    pushTest(endpoint) {
      return postJson(frontPath("/push/test"), endpoint ? { endpoint } : {});
    },
    async uploadAttachment(host, file, onProgress, signal) {
      const headers = { "X-Fyr-Filename": encodeURIComponent(file.name || "file"), "Content-Type": file.type || "application/octet-stream" };
      const a = await upload(hostPath(host, "/attachments"), file, headers, onProgress, signal);
      const j = obj(a.json) as Partial<UploadReply> & { error?: string };
      if (a.status !== null && a.status >= 200 && a.status < 300 && j.id) return { ok: true, reply: j as UploadReply };
      if (a.status === 0) return { ok: false, status: 0, error: "cancelled" };
      return { ok: false, status: a.status, error: a.stalled ? "the host stopped answering" : typeof j.error === "string" ? j.error : undefined };
    },
    attachmentUrl,
    async uploadProjectIcon(host, projectId, file) {
      try {
        const r = await request(hostPath(host, `/projects/${encodeURIComponent(bare(host, projectId))}/icon`), { method: "POST", raw: file, headers: { "Content-Type": file.type || "application/octet-stream" } });
        return r.ok && (obj(r.json) as { ok?: boolean }).ok !== false ? { ok: true } : { ok: false, error: replyError(r) };
      } catch {
        return failed(UNREACHABLE);
      }
    },
    previewUrl,
    async commands(source) {
      const path =
        "threadId" in source
          ? `/threads/${encodeURIComponent(bare(source.host, source.threadId))}/commands`
          : `/commands?cwd=${encodeURIComponent(source.cwd)}&profile=${encodeURIComponent(source.profile)}`;
      return read(hostPath(source.host, path), decodeCommands);
    },
    threadLoad: (host, threadId, procs) => read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/load${procs ? "?procs=1" : ""}`), decodeThreadLoad),
    changes: (host, threadId) => read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/changes`), decodeChanges),
    filePatch: (host, threadId, path, since) => read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/changes?path=${encodeURIComponent(path)}${since ? `&since=${encodeURIComponent(since)}` : ""}`), (j) => decodeFilePatch(j, path)),
    providers: (host) => read(hostPath(host, "/providers"), decodeProviders),
    providersFound: (host) => read(hostPath(host, "/providers/found"), arr<FoundDTO>),
    autoMerge: (host) => read(hostPath(host, "/autoMerge"), arr<AutoMergeRepo>),
    autoDeploy: (host) => read(hostPath(host, "/autoDeploy"), decodeObject<AutoDeploySetting>),
    updates: (host) => read(hostPath(host, "/updates"), decodeUpdates),
    setup: (host) => read(hostPath(host, "/setup"), decodeSetup),
    systemAgents: (host) => read(hostPath(host, "/systemAgents"), decodeSystemAgents),
    authState: () => read(frontPath("/auth/state"), decodeAuthState),
    peerState: () => read(frontPath("/peer/state"), decodePeerState),
    peerAct: (action, body) => mutate(frontPath(`/peer/${action}`), body),
    authAct: (action, body) => mutate(frontPath(`/auth/${action}`), body),
    profiles: (host) => eachOne<Profile>(host, "/profiles"),
    // Slice 2b: each quota names the host it was read from, so its provider's name is that host's.
    async quota() {
      const lists = await Promise.all(addressable(hostsNow()).filter((h) => h.online).map(async (h) => (await eachOne<Quota>(h.id, "/quota")).map((q) => ({ ...q, host: h.name, hostId: h.id }))));
      return lists.flat();
    },
    async usage(q, only) {
      // only: each host to ask and its own filter (a project's id is its host's); without it every online host.
      const on = addressable(hostsNow()).filter((h) => h.online && (!only || h.id in only));
      const rs = await Promise.all(on.map((h) => read(hostPath(h.id, `/usage${usageSearch(only ? { ...q, where: { ...q.where, ...only[h.id] } } : q)}`), (j) => decodeUsage(j, h.id, h.name))));
      return { hosts: rs.flatMap((r) => (r.ok ? [r.data] : [])), failed: on.filter((_, i) => !rs[i].ok).map((h) => h.name) };
    },
    async usageOverhead(q, only) {
      const on = addressable(hostsNow()).filter((h) => h.online && (!only || h.id in only));
      const rs = await Promise.all(on.map((h) => read(hostPath(h.id, `/usage/overhead${usageSearch({ ...q, group: [], where: { ...q.where, ...(only?.[h.id] ?? {}) } })}`), (j) => decodeOverhead(j, h.id, h.name))));
      return { hosts: rs.flatMap((r) => (r.ok ? [r.data] : [])), failed: on.filter((_, i) => !rs[i].ok).map((h) => h.name) };
    },
    async usageQuota() {
      const on = addressable(hostsNow()).filter((h) => h.online);
      const rs = await Promise.all(on.map((h) => read(hostPath(h.id, "/usage/quota"), (j) => decodeUsageQuota(j, h.id, h.name))));
      return { hosts: rs.flatMap((r) => (r.ok ? [r.data] : [])), failed: on.filter((_, i) => !rs[i].ok).map((h) => h.name) };
    },
    async load() {
      const lists = await Promise.all(
        addressable(hostsNow())
          .filter((h) => h.online)
          .map(async (h) => (await eachOne<HostLoad>(h.id, "/load")).map((l) => stampLoad(l, h.id))),
      );
      return lists.flat();
    },
    async handoverPlan(host, threadId, profile) {
      const q = profile ? `?profile=${encodeURIComponent(profile)}` : "";
      return read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/handover${q}`), (j) => {
        const plan = parsePlan(j);
        if (!plan) throw new Error("The host sent no handover plan");
        return plan;
      });
    },
    async boardVisit() {
      // Each host keeps the owner's boardSeenAt (F13); until the store is per host the first host's is the one returned.
      const seen = await Promise.all(
        addressable(hostsNow())
          .filter((h) => h.online)
          .map(async (h) => {
            try {
              const r = await request(hostPath(h.id, "/board/visit"), { method: "POST", body: {} });
              const seenAt = obj(r.json).seenAt;
              return r.ok && typeof seenAt === "string" ? seenAt : null;
            } catch {
              return null;
            }
          }),
      );
      return seen.find((x) => x !== null) ?? null;
    },
    fileStat: (host, threadId, paths) =>
      read(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/files/stat`), decodeFileStats, { method: "POST", body: { paths } }),
    async fileText(host, threadId, path, signal) {
      try {
        const text = await requestText(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/files?path=${encodeURIComponent(path)}`), signal);
        return text === null ? failed("no such file") : { ok: true, data: text };
      } catch {
        return failed(UNREACHABLE);
      }
    },
    forwardUrl: (host, threadId, port, rest) => forwardOpenPath(host, bare(host, threadId), port, rest),
    fileUrl: (host, threadId, path) => (host ? hostUrl(host, `/threads/${encodeURIComponent(bare(host, threadId))}/files?path=${encodeURIComponent(path)}`) : ""),
    searchThreads: (host, query, ids, signal) => read(hostPath(host, "/search"), decodeHits, { method: "POST", body: { query, ids }, signal, timeoutMs: SEARCH_TIMEOUT_MS }),
    async prDetail(host, threadId, fresh, prUrl) {
      try {
        const q = new URLSearchParams();
        if (fresh) q.set("fresh", "1");
        if (prUrl) q.set("pr", prUrl);
        const qs = q.toString();
        const r = await request(hostPath(host, `/threads/${encodeURIComponent(bare(host, threadId))}/pr${qs ? `?${qs}` : ""}`));
        const j = obj(r.json);
        if (!r.ok && typeof j.error !== "string") return { error: `HTTP ${r.status}` };
        return typeof j.error === "string" ? { error: j.error } : decodePrReply(j);
      } catch {
        return { error: "Fyr is not reachable." };
      }
    },
    async presence(open, device) {
      try {
        const body = open ? { host: open.host, threadId: bare(open.host, open.threadId), device } : { host: "", threadId: "", device };
        await request(frontPath("/presence"), { method: "POST", body, keepalive: true });
      } catch {
        /* best effort */
      }
    },
    async pushStatus(endpoint) {
      try {
        const r = await request(frontPath("/push/status"), { method: "POST", body: { endpoint } });
        const known = obj(r.json).known;
        return r.ok && typeof known === "boolean" ? known : null;
      } catch {
        return null;
      }
    },
  };
}

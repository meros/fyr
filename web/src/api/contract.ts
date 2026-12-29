// One contract (V0.api-contract): no method of the Api rejects, whatever the host or the network does.
// - A read whose caller shows why it failed answers `Result<T>`: `{ ok: true, data }` (with `readAt` when an offline
//   host's last copy answers) or `{ ok: false, error }`, the reason in words a screen can show.
// - A read whose caller has nothing to show for a failure answers its empty value, as documented on it: `null` for one
//   record (thread, fullEvent, pushStatus, boardVisit), `[]` for a list over the hosts (profiles, quota, load).
// - A command, a write and an upload answer `{ ok, error }` (CommandReply, PushReply, UploadResult, the mutations).
// A caller therefore needs no catch for an Api call; the mock Api (mock/mock-api.ts) keeps the same contract.

import type { PushHidden } from "../state/hidden.ts";
import type { PushPrefs } from "../pwa/push.ts";
import type { OwnerMarks } from "../features/hosts/host-mark.ts";
import type { DeployProgress } from "../features/hosts/deploy.ts";
import type { Conn, ThreadPatch } from "../state/store.ts";
import type { CommandReply, FsDir, FsListing } from "../state/types/state.ts";
import type { FyrEvent } from "../state/types/events.ts";
import type { Profile, Project, ProjectGroup, ProviderPolicy } from "../state/types/project.ts";
import type { ThreadDTO } from "../state/types/thread.ts";
import type { UploadReply } from "../features/thread/attach.ts";
import type { FileStat } from "../features/thread/filelinks.ts";
import type { HostInfo } from "../features/hosts/hosts.ts";
import type { Snapshot } from "./hostfeed.ts";
import type { HostId } from "../state/hostid.ts";
import type { Quota } from "../features/providers/quota.ts";
import type { HostOverhead, HostUsage, HostUsageQuota, UsageQuery } from "../features/providers/usage.ts";
import type { HostLoad } from "../features/hosts/host-load.ts";
import type { ThreadLoadReply } from "../features/thread/thread-load.ts";
import type { FoundDTO, ProviderDTO } from "../features/providers/providers.ts";
import type { AutoDeploySetting, AutoMergeRepo } from "../features/changes/automerge.ts";
import type { UpdatesView } from "../features/hosts/updates.ts";
import type { SetupReport } from "../features/hosts/setup.ts";
import type { AuthState } from "../features/hosts/devices.ts";
import type { PeerState } from "../features/hosts/peers.ts";
import type { SystemAgentsView } from "../features/providers/system-agents.ts";
import type { ChangesDTO, FilePatchDTO } from "../features/changes/changes.ts";
import type { PrReply } from "../features/changes/pr.ts";
import type { SlashCommand } from "../features/thread/slash.ts";
import type { HandoverPlan } from "../features/thread/handover.ts";

export interface ApiHandlers {
  /** Slice 2b: the front's state and each host's own, by install id */
  state(snap: Snapshot): void;
  thread(t: ThreadDTO): void;
  /** V0.39: where an update of Fyr is, on the host it names (`p.host`) */
  deploy?(p: DeployProgress): void;
  /** V0.147: a host's stall */
  stall?(host: HostId, raw: unknown): void;
  /** V0.merge-train: a host's merge trains moved */
  trains?(host: HostId, raw: unknown): void;
  /** V0.goals-client: a host's goals moved; `raw` is the whole list */
  goals?(host: HostId, raw: unknown): void;
  /** V0.workspace-stacks-try-ship: a host's stacks or live slots changed */
  stacks?(host: HostId, raw: unknown): void;
  liveSlots?(host: HostId, raw: unknown): void;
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
  /** V0.front-live-copy: a host's providers changed (the front's own event) */
  profiles?(host: HostId, ps: Profile[]): void;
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
  /** V0.157: approve (code or id), deny, revoke (sign out on every host), allow (a signed-out device again), add (a one-time link and its QR code), mode (browser way in). */
  authAct(action: "approve" | "deny" | "revoke" | "allow" | "add" | "mode" | "readonly" | "unlock-setup" | "unlock-remove", body: Record<string, unknown>): Promise<{ ok: boolean; error?: string } & Record<string, unknown>>;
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
export function mockScenario(search: string): string | null {
  const m = /[?&]mock=([^&]*)/.exec(search);
  if (!m || m[1] === "0" || m[1] === "") return null;
  return decodeURIComponent(m[1]);
}

/** V0.deploy-done-hold: `?mock=…&okhold=1` keeps a success on the update status until the page is left, so the layout
 *  check measures it at its own pace instead of racing its few seconds. Only the mock; read once at load (the phone
 *  app rewrites the URL when it starts). */
export const MOCK_OK_HOLD = typeof location !== "undefined" && !!mockScenario(location.search) && new URLSearchParams(location.search).get("okhold") === "1";

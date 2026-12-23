// The one place where host JSON becomes client types (SPEC 0.5 V0.24). The host
// omits empty fields (Go omitempty), so every field a screen reads without a
// check gets its empty value here, and nothing past this point needs `?? ""`.
import { decodeHosts } from "../features/hosts/hosts.ts";
import { decodeGroupProviders, decodeProjectGroups } from "../features/projects/project-groups.ts";
import type { HostId } from "../state/hostid.ts";
import type { Attention, Decision, Issue, Thread } from "../state/types/thread.ts";
import type { Change, ChangePhase, Offer, OfferRun } from "../state/types/change.ts";
import type { FsDir, FsListing, StateDTO } from "../state/types/state.ts";
import type { NewProjectDraft, Project } from "../state/types/project.ts";
import type { FileStat } from "../features/thread/filelinks.ts";
import type { PeerState } from "../features/hosts/peers.ts";
import type { SlashCommand } from "../features/thread/slash.ts";
import type { SearchHit } from "./contract.ts";
import type { SystemAgentsView } from "../features/providers/system-agents.ts";
import type { SetupReport } from "../features/hosts/setup.ts";
import type { UpdatesView } from "../features/hosts/updates.ts";
import type { ProviderDTO } from "../features/providers/providers.ts";
import type { PrDetail, PrReply } from "../features/changes/pr.ts";
import type { AuthState } from "../features/hosts/devices.ts";

export const str = (v: unknown): string => (typeof v === "string" ? v : "");
export const arr = <T>(v: unknown): T[] => (Array.isArray(v) ? (v as T[]) : []);
/** A JSON object, or undefined for anything else (an array, null, a scalar): a decoder's way to refuse a shape. */
export const asObject = (v: unknown): Record<string, unknown> | undefined => (v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : undefined);
export const obj = (v: unknown): Record<string, unknown> => asObject(v) ?? {};
/** The non-empty strings of a list, each once, in order; what is not a list is none. */
export const strings = (v: unknown): string[] => [...new Set(arr<unknown>(v).filter((x): x is string => typeof x === "string" && !!x))];
/** The boolean fields of an object; what is not an object has none. */
export const flags = (v: unknown): Record<string, boolean> => Object.fromEntries(Object.entries(obj(v)).filter((e): e is [string, boolean] => typeof e[1] === "boolean"));

/** V0.web-helpers: JSON text through a decoder. The fallback when there is no text, it does not parse, or the decoder
 *  refuses its shape (returns undefined): never an exception, never a value of the wrong type. */
export function parseJson<T>(raw: string | null | undefined, decode: (v: unknown) => T | undefined, fallback: T): T {
  if (raw === null || raw === undefined || raw === "") return fallback;
  try {
    return decode(JSON.parse(raw)) ?? fallback;
  } catch {
    return fallback;
  }
}

const NO_ATTENTION: Attention = { state: "seen", section: "seen", reason: "" } as Attention;

/** A prefill without a name is none (V0.30, V0.55). */
function decodeDraft(raw: unknown): NewProjectDraft | undefined {
  const s = obj(raw);
  const name = str(s.name).trim();
  return name ? { name, folder: str(s.folder) } : undefined;
}

const PHASES: readonly string[] = ["working", "review", "landed", "live", "abandoned", "reverted"] satisfies ChangePhase[];
const OWNERS = ["agent", "observed", "owner"] as const;

/** The records of a list: what is not an object is none. */
const records = (v: unknown): Record<string, unknown>[] => arr<unknown>(v).filter((x): x is Record<string, unknown> => !!asObject(x));

/** A change with the fields the screens read without a check (`updatedAt` sorts the list, `phase` picks the chip). */
export function decodeChange(raw: Record<string, unknown>): Change {
  const c = raw as unknown as Change;
  return {
    ...c,
    id: str(c.id),
    key: str(c.key),
    kind: str(c.kind),
    title: str(c.title),
    phase: (PHASES.includes(c.phase) ? c.phase : "working") as ChangePhase,
    phaseBy: (OWNERS as readonly unknown[]).includes(c.phaseBy) ? c.phaseBy : "observed",
    createdAt: str(c.createdAt),
    updatedAt: str(c.updatedAt),
    ...(c.offers !== undefined ? { offers: records(c.offers).map(decodeOffer) } : {}),
    ...(c.runs !== undefined ? { runs: records(c.runs).map(decodeRun) } : {}),
  };
}

export function decodeOffer(raw: Record<string, unknown>): Offer {
  const o = raw as unknown as Offer;
  return { ...o, id: str(o.id), label: str(o.label), digest: str(o.digest), by: o.by === "agent" ? "agent" : "observed" };
}

export function decodeRun(raw: Record<string, unknown>): OfferRun {
  const r = raw as unknown as OfferRun;
  return { ...r, action: str(r.action), label: str(r.label), by: str(r.by), at: str(r.at), ok: r.ok === true };
}

/** Slice 2b: a thread is decoded into the state of the host it came in, so its host is that one whatever it says. */
export function decodeThread(raw: unknown, host: HostId): Thread {
  const t = obj(raw) as unknown as Thread;
  const a = obj(t.attention);
  return {
    ...t,
    hostId: host,
    id: str(t.id),
    title: str(t.title),
    cwd: str(t.cwd),
    project: str(t.project),
    newProject: decodeDraft(t.newProject),
    profile: str(t.profile),
    model: str(t.model),
    createdAt: str(t.createdAt),
    updatedAt: str(t.updatedAt),
    running: t.running === true,
    decisions: arr(t.decisions),
    tasks: arr(t.tasks),
    plan: records(t.plan)
      .filter((s) => typeof s.text === "string")
      .map((s) => ({ text: s.text as string, status: (s.status === "active" || s.status === "done" ? s.status : "pending") as "pending" | "active" | "done" })),
    changes: records(t.changes).map(decodeChange),
    // V0.thread-issues: an issue the header can draw (a URL and a number), with the fields it sorts by.
    issues: records(t.issues)
      .filter((i) => typeof i.url === "string" && typeof i.number === "number")
      .map((i) => ({ ...i, repo: str(i.repo), at: str(i.at), via: str(i.via) }) as unknown as Issue),
    offers: records(t.offers).map(decodeOffer),
    runs: records(t.runs).map(decodeRun),
    outbox: arr(t.outbox),
    conduct: { reads: t.conduct?.reads === "step" || t.conduct?.reads === "turn" ? t.conduct.reads : undefined },
    unavailable: obj(t.unavailable) as Record<string, string>,
    attention: typeof a.section === "string" && typeof a.state === "string" ? ({ ...NO_ATTENTION, ...a } as Attention) : NO_ATTENTION,
    // V0.cold-threads-client: a cold thread is its row only; the lists above default to empty for it as for any other
    ...("cold" in t ? { cold: t.cold === true } : {}),
  };
}

export function decodeProject(raw: unknown): Project {
  const p = obj(raw) as unknown as Project;
  const icon = obj(p.icon);
  return {
    ...p,
    name: str(p.name),
    color: str(p.color),
    icon: { kind: str(icon.kind) || "monogram", value: str(icon.value) },
    folder: str(p.folder),
  };
}

/** The state with its threads decoded (#41). */
type DecodedState = Omit<StateDTO, "threads"> & { threads: Thread[] };

/** One host's state (slice 2b), its threads that host's. */
export function decodeState(raw: unknown, host: HostId): DecodedState {
  const s = obj(raw) as unknown as StateDTO;
  return {
    ...s,
    now: str(s.now),
    user: str(s.user),
    threads: arr(s.threads).map((t) => decodeThread(t, host)).filter((t) => t.id),
    projects: arr(s.projects).map(decodeProject),
    actions: arr(s.actions),
    profiles: arr(s.profiles),
    hosts: decodeHosts(s.hosts),
    projectOrder: Array.isArray(s.projectOrder) ? s.projectOrder.filter((x): x is string => typeof x === "string") : undefined,
    projectGroups: Array.isArray(s.projectGroups) ? decodeProjectGroups(s.projectGroups) : undefined,
    groupProviders: s.groupProviders && typeof s.groupProviders === "object" ? decodeGroupProviders(s.groupProviders) : undefined,
    deploy: s.deploy && typeof s.deploy === "object" && typeof (s.deploy as { phase?: unknown }).phase === "string" ? s.deploy : null,
  };
}

/** #41: the decision the thread waits on (the host sends the oldest first), or null. */
export function currentDecision(t: Pick<Thread, "decisions">): Decision | null {
  return t.decisions[0] ?? null;
}

// ---- V0.dto-contract-fixtures: the readers of the other DTO endpoints (api.ts), checked against the Go fixtures ----

/** A settings object as sent: an empty or null body is an empty object, which the page reads with its own defaults. */
export const decodeObject = <T>(raw: unknown): T => obj(raw) as T;

/** GET /api/fs/list: a folder and its subfolders; the asked path when the host names none. */
export function decodeFsListing(raw: unknown, path: string): FsListing {
  const l = obj(raw);
  return { path: str(l.path) || path, parent: str(l.parent), dirs: arr<FsDir>(l.dirs) };
}

/** GET /api/fs/recent and /api/fs/repos: a list of folders. */
export const decodeDirs = (raw: unknown): FsDir[] => arr<FsDir>(obj(raw).dirs);

/** GET /api/threads/{id}/commands, /api/commands: the slash commands. */
export const decodeCommands = (raw: unknown): SlashCommand[] => arr<SlashCommand>(obj(raw).commands);

/** POST /api/search: the threads the model picked. */
export const decodeHits = (raw: unknown): SearchHit[] => arr<SearchHit>(obj(raw).hits);

/** POST /api/threads/{id}/files/stat: the named files that exist; one without a path is none. */
export const decodeFileStats = (raw: unknown): FileStat[] => arr<FileStat>(obj(raw).files).filter((f) => !!asObject(f) && typeof f.path === "string" && typeof f.abs === "string");

// A Go slice without omitempty arrives as null when it is nil (the fixtures' "nullable" paths): each reader below
// turns the lists its type calls lists into lists.

/** GET /api/front/peer/state. */
export function decodePeerState(raw: unknown): PeerState {
  const s = obj(raw) as unknown as PeerState;
  return { ...s, members: arr(s.members), candidates: arr(s.candidates), ignored: arr(s.ignored) };
}

/** GET /api/systemAgents. */
export function decodeSystemAgents(raw: unknown): SystemAgentsView {
  const v = obj(raw) as unknown as SystemAgentsView;
  return { ...v, jobs: arr(v.jobs), providers: arr<SystemAgentsView["providers"][number]>(v.providers).map((p) => ({ ...p, models: arr(obj(p).models) })) };
}

/** GET /api/setup. */
export function decodeSetup(raw: unknown): SetupReport {
  const r = obj(raw) as unknown as SetupReport;
  return { ...r, steps: arr(r.steps) };
}

/** GET /api/updates. */
export function decodeUpdates(raw: unknown): UpdatesView {
  const v = obj(raw) as unknown as UpdatesView;
  return { ...v, updates: arr(v.updates), ...(asObject(v.github) ? { github: { ...v.github!, uses: arr(v.github!.uses) } } : {}) };
}

/** GET /api/providers. */
export const decodeProviders = (raw: unknown): ProviderDTO[] =>
  arr<ProviderDTO>(raw)
    .filter((p) => !!asObject(p))
    .map((p) => ({ ...p, models: arr(p.models), efforts: arr(p.efforts), ...(p.catalog !== undefined ? { catalog: arr(p.catalog) } : {}), ...(asObject(p.mcp) ? { mcp: { ...p.mcp!, servers: arr(p.mcp!.servers) } } : {}) }));

/** GET /api/threads/{id}/pr: the detail, or the host's {error}. */
export function decodePrReply(raw: unknown): PrReply {
  const d = obj(raw) as unknown as PrDetail;
  return { ...d, labels: arr(d.labels), reviews: arr(d.reviews), checks: arr(d.checks), threads: arr<PrDetail["threads"][number]>(d.threads).map((t) => ({ ...t, comments: arr(obj(t).comments) })) };
}

/** GET /api/front/auth/state. */
export function decodeAuthState(raw: unknown): AuthState {
  const s = obj(raw) as unknown as AuthState;
  return { ...s, devices: arr(s.devices), blocked: arr(s.blocked) };
}

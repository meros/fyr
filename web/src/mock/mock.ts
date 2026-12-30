// A tiny in-memory fyrd over the fixtures of ?mock=1, ?mock=2 (mock-fixtures.ts) and ?mock=rail (mock-rail.ts):
// commands change the fixtures and push thread upserts, so the UI can be clicked through without a host.

import type { Change } from "../state/types/change.ts";
import type { CommandReply, FsDir, FsListing, StateDTO } from "../state/types/state.ts";
import type { Project } from "../state/types/project.ts";
import type { FyrEvent } from "../state/types/events.ts";
import type { ThreadDTO } from "../state/types/thread.ts";
import type { PrReply } from "../features/changes/pr.ts";
import { mockPrDetail } from "./mock-pr.ts";
import { mockViewed } from "./mock-changes.ts";
import { MOCK_HOSTS, mockLinked, mockParam, railNow } from "./mock-util.ts";
import type { SlashCommand } from "../features/thread/slash.ts";
import type { DeployProgress } from "../features/hosts/deploy.ts";
import { baseName } from "../features/projects/paths.ts";
import { assistantText, ev } from "./mock-events.ts";
import { NOT_RUNNING, base, fullFixture, sparseFixture, withMany } from "./mock-fixtures.ts";
import { MOCK_JUMPS, railFixture } from "./mock-rail.ts";
import { MOCK_HOME, mockProjects, mockQuietUntil, mockTree } from "./mock-projects.ts";
import { mockDeploy, mockHostOf, mockHosts, mockLabTrusted } from "./mock-hosts.ts";

/** The fixture's one state: the hosts' records together, and the front's own host (its name, install id and machine), which
 *  mock-api.ts splits into one state per host as the real front's hosts send them. */
type MockState = StateDTO & { host?: string; hostId?: string; machine?: string };

interface MockServer {
  buildId: string;
  state(): MockState;
  subscribe(h: { thread(t: ThreadDTO): void; event(e: FyrEvent): void; project?(p: Project): void }): void;
  command(commandId: string, action: string, threadId: string | undefined, args: Record<string, unknown>): CommandReply;
  events(threadId: string, after: number, limit: number): FyrEvent[];
  pushKey(): string;
  pushSubscribe(subscription: PushSubscriptionJSON, device: string): { ok: boolean; error?: string };
  pushUnsubscribe(endpoint: string): { ok: boolean; error?: string };
  pushTest(): { ok: boolean; error?: string };
  /** subscriptions stored in memory, by endpoint */
  pushSubscriptions(): { endpoint: string; device: string }[];
  /** V0.42: the host folder picker over a small mock home folder */
  fsList(path: string): FsListing;
  fsRecent(): FsDir[];
  fsRepos(): FsDir[];
  fsMkdir(parent: string, name: string): string;
  /** the in-memory attachment store (V0.18) */
  putAttachment(name: string, mediaType: string, size: number): { id: string; name: string; size: number; mediaType: string; path: string };
  /** the PR tab's detail (V0.43) */
  prDetail(threadId: string, prUrl?: string): PrReply;
  /** V0.mock-contract: start from a real host's threads and projects (test/mock-contract.test.ts). */
  seed(threads: ThreadDTO[], projects: Project[]): void;
}

/** A P-256 public key in the VAPID format; the mock has no private key and never pushes. */
const MOCK_VAPID_KEY = "BDJF2xtzzliD3JVf2tm-yBnwg5fyq3ePXxiuCwxmswDZykUsCBJdi4cRLPO3Q3EvmJ_7ngetcIYIviMRUSCaUV0";

export function createMockServer(scenario: string, real0: number): MockServer {
  // ?mock=rail runs on the design's clock (14:32 today), so times read as in the frame.
  const now0 = scenario === "rail" ? railNow(real0) : real0;
  const clock = () => now0 + (Date.now() - real0);
  const fx = withMany(scenario === "2" ? sparseFixture(now0) : scenario === "rail" ? railFixture(now0) : fullFixture(now0), MOCK_MANY, MOCK_TALL, now0);
  // V0.home-next-decision: &calm=1 leaves out every thread that needs the owner, so the status screen is all clear.
  const threads = new Map(
    [...fx.threads, ...siblingMerges(fx.threads, MOCK_MERGES)]
      .filter((t) => !MOCK_CALM || t.attention?.section !== "needs" || (MOCK_MERGES > 0 && t.id.startsWith("t_effect")))
      .map((t) => {
        const brief = MOCK_BRIEF || (MOCK_MERGES ? "low" : "");
        let out = brief ? withBrief(t, brief) : t;
        if (MOCK_SCOPE || MOCK_ELSEWHERE) out = withPrChange(out, MOCK_SCOPE, MOCK_ELSEWHERE === "seen" ? undefined : new Date(clock()).toISOString());
        return [out.id, out] as const;
      }),
  );
  const events = fx.events;
  /** V0.101: the needs the mock host left out while the owner parked them (Undo brings them back). */
  const parkedNeeds = new Map<string, NonNullable<Change["need"]>>();
  const replies = new Map<string, CommandReply>();
  const subs = new Map<string, { endpoint: string; device: string }>();
  const files = new Map<string, { id: string; name: string; mediaType: string; size: number }>();
  let fileSeq = 1;
  const attachmentsOf = (args: Record<string, unknown>) =>
    (Array.isArray(args.attachments) ? (args.attachments as string[]) : []).map((aid) => files.get(aid)).filter((x): x is NonNullable<typeof x> => !!x);
  let sub: { thread(t: ThreadDTO): void; event(e: FyrEvent): void; project?(p: Project): void; deploy?(p: DeployProgress): void } | null = null;
  let projects = mockProjects(now0);
  // V0.139: with &hosts=2 a project lives on lab, so its screen and New thread can show another host's project.
  // A front stamps every project with its host (V0.55); the fixture's are desk's.
  if (MOCK_HOSTS) projects = [...projects.map((p) => ({ ...p, host: p.host ?? "desk" })), { id: "p_arm", name: "Robot arm", folder: "/home/owner/experiments/robot-arm", host: "lab", threads: 0, lastUsed: new Date(now0 - 86_400_000).toISOString() },
    { id: "p_srv", name: "Server ops", folder: "/home/owner/ops", host: "host-b", threads: 0, lastUsed: new Date(now0 - 2 * 86_400_000).toISOString() }];
  // V0.46: ?quiet=<projectId> puts that project in quiet hours that started an hour ago and end in two hours, and
  // gives it a second window (weekends, ten hours ahead) so the project screen shows two rows (decision 0014 addendum).
  if (MOCK_QUIET) {
    const hm = (ms: number) => { const d = new Date(ms); return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`; };
    const quiet = [{ from: hm(now0 - 3600_000), to: hm(now0 + 2 * 3600_000) }, { from: hm(now0 + 10 * 3600_000), to: hm(now0 + 11 * 3600_000), days: ["sat", "sun"] }];
    // V0.quiet-lift: &lift=1 lifts that quiet for the next 30 minutes, as the project page's hold does.
    const lift = MOCK_LIFT ? { quietLift: new Date(now0 + 30 * 60_000).toISOString() } : {};
    projects = projects.map((p) => (p.id === MOCK_QUIET ? { ...p, quiet, ...lift } : p));
  }
  // V0.project-archive: ?archived=<projectId> archives that project and shelves its threads, as the host does.
  if (MOCK_ARCHIVED) {
    const at = new Date(now0 - 3 * 86_400_000).toISOString();
    const ap = projects.find((p) => p.id === MOCK_ARCHIVED);
    projects = projects.map((p) => (p.id === MOCK_ARCHIVED ? { ...p, archivedAt: at } : p));
    for (const t of threads.values()) if (ap && (t.projectId ?? (t.project === ap.name ? ap.id : undefined)) === ap.id && !t.archivedAt) threads.set(t.id, { ...t, shelvedAt: at });
  }
  // V0.approval-rules: &approval=1 turns on the approval judge for acme/web with rules, so its page shows the rules.
  if (mockParam("approval") === "1")
    projects = projects.map((p) => (p.id === "p_web" ? { ...p, toolApproval: "auto", approvalRules: "scripts/review-status.sh only marks a PR's review state; allow it.\nscripts/deploy-status.sh is read-only; allow it." } : p));
  // V0.approval-rule-suggest: &approval=rule files the approval thread in acme/web after five allows of its shape (&allows=N for fewer).
  if (mockParam("approval") === "rule") {
    projects = projects.map((p) => (p.id === "p_web" ? { ...p, toolApproval: "auto", ruleTally: { "gh-local-mark review": { allows: Number(mockParam("allows") ?? 5) } } } : p));
    const t = threads.get("t_approval");
    if (t) threads.set("t_approval", { ...t, projectId: "p_web", project: "acme/web" });
  }
  // V0.46: the host computes quietUntil; the mock does the same for its own clock.
  const withQuiet = (p: Project): Project => {
    // V0.quiet-lift: while a lift runs the project is not quiet.
    const lifted = !!p.quietLift && Date.parse(p.quietLift) > clock();
    const u = lifted ? undefined : mockQuietUntil(p.quiet, clock(), p.quietNow);
    const { quietUntil: _, ...rest } = p;
    return u ? { ...rest, quietUntil: u } : rest;
  };
  const tree = mockTree([...fx.threads.map((t) => t.cwd), ...projects.map((p) => p.folder ?? "")].filter((p) => p.startsWith(MOCK_HOME)));
  const expand = (p: string) => (p.trim() === "~" || p.trim() === "" ? MOCK_HOME : p.trim().startsWith("~/") ? MOCK_HOME + p.trim().slice(1) : p.trim()).replace(/\/+$/, "") || "/";
  const dirOf = (p: string): FsDir => ({ name: baseName(p), path: p, repo: tree.repos.has(p) || undefined });
  const fast = (ms: number, f = 0) => ((globalThis as { __fyrFastMock?: boolean }).__fyrFastMock ? f : ms);
  const putProject = (p: Project) => {
    projects = projects.some((x) => x.id === p.id) ? projects.map((x) => (x.id === p.id ? p : x)) : [...projects, p];
    setTimeout(() => sub?.project?.(withQuiet(p)), fast(30));
    return p;
  };
  const projectIdFor = (t: ThreadDTO) => t.projectId ?? projects.find((p) => p.name === t.project)?.id;
  // V0.30, V0.55: what "New project from this thread" starts with, as the host computes it (no scratch, no home, no
  // folder a project has).
  const draftFor = (t: ThreadDTO): ThreadDTO["newProject"] => {
    if (!t.cwd || t.cwd.includes("/scratch/") || t.cwd === MOCK_HOME || projects.some((p) => p.folder === t.cwd)) return undefined;
    return { name: t.cwd.split("/").pop() ?? "", folder: t.cwd };
  };
  const dtoOf = (t: ThreadDTO): ThreadDTO => {
    const pid = projectIdFor(t);
    const q = withQuiet(projects.find((p) => p.id === pid) ?? { name: "" }).quietUntil;
    // V0.33: the outbox is what the mock agent has not read yet, as the host sends it.
    const outbox = [...unread].filter(([, tid]) => tid === t.id).map(([id]) => ({ id, state: unreadState.get(id) ?? "queued" }));
    return mockHostOf({ ...t, projectId: pid, newProject: draftFor(t), quietUntil: q, outbox: outbox.length ? outbox : undefined }, clock());
  };
  let nextId = 1;

  // V0.hold-and-stopped: nothing left to wait for: finished with the agent's word, else stopped. A fixture's thread that
  // is in Finished stays there when it is only marked seen or unseen.
  const ended = (t: ThreadDTO, state: ThreadDTO["attention"]["state"]): ThreadDTO["attention"] => ({ state, section: "seen", reason: "", ...(t.settleAsk || (t.attention.section === "seen" && t.attention.group !== "stopped") ? {} : { group: "stopped" }) });

  /** V0.merged-card-goes: the host's read found t_effect's PR ended on GitHub: its ask is void. */
  const endElsewhere = (t: ThreadDTO, state: "MERGED" | "CLOSED") => {
    const at = new Date(clock()).toISOString();
    const pr = t.pr ? { ...t.pr, state, checkedAt: at } : t.pr;
    put(t, {
      pr,
      decisions: [],
      changes: (t.changes ?? []).map((x) => (x.id === "c_effect" && pr ? { ...x, pr, phase: state === "MERGED" ? ("landed" as const) : ("abandoned" as const), need: undefined, updatedAt: at } : x)),
      attention: ended(t, "seen"),
    });
  };

  const put = (t: ThreadDTO, patch: Partial<ThreadDTO>) => {
    const n: ThreadDTO = { ...t, ...patch, updatedAt: new Date(clock()).toISOString() };
    n.projectId = n.projectId ?? projectIdFor(n);
    // V0.project-archive: new work (a run, a question) brings a shelved thread back; the project stays archived.
    if (n.shelvedAt && (n.running || n.decisions?.length)) n.shelvedAt = null;
    threads.set(n.id, n);
    setTimeout(() => sub?.thread(dtoOf(n)), fast(30));
    return n;
  };
  const emit = (id: string, type: string, data: unknown) => {
    const list = (events[id] ??= []);
    const e = ev((list.at(-1)?.seq ?? 0) + 1, clock(), id, type, data);
    list.push(e);
    setTimeout(() => sub?.event(e), fast(20));
  };
  // V0.app-state-renders: the render count (scripts/render-count.mjs) sends one live update of a thread, as the host's
  // stream does, and measures what it re-renders.
  if (MOCK_MANY && typeof window !== "undefined") (window as unknown as { __fyrMockTouch?: (id: string) => void }).__fyrMockTouch = (id) => { const t = threads.get(id); if (t) put(t, { activityAt: new Date(clock()).toISOString() }); };
  if (MOCK_MANY && MOCK_LOAD && typeof window !== "undefined") {
    const padded = [...threads.keys()].filter((id) => /_m\d+$/.test(id));
    let i = 0;
    setInterval(() => {
      const id = padded[(i * 7919) % padded.length];
      i++;
      const t = threads.get(id);
      if (t) put(t, { activityAt: new Date(clock()).toISOString() });
      // Every other update is a message on one of the first padded threads, so an open one gets live events too.
      if (i % 2) emit(padded[i % Math.min(padded.length, 12)], "msg", assistantText(`Live line ${i}: still working on it.`));
    }, 1000 / MOCK_LOAD);
  }
  // V0.conversation-jumps: the layout test makes the agent say something while the owner reads further up.
  if (MOCK_JUMPS && typeof window !== "undefined") (window as unknown as { __fyrMockSay?: (id: string, text: string) => void }).__fyrMockSay = (id, text) => emit(id, "msg", assistantText(text));
  const quiet = { ...NOT_RUNNING };
  // V0.mock-contract: what a thread shows once a mark that keeps it unread lifts, as the host computes it: a turn the
  // owner has not read since (activityAt after seenAt) is Unread. The mock's own threads carry no seenAt, so an archive
  // also remembers that it was Unread.
  const unreadAtArchive = new Set<string>();
  const readState = (t: ThreadDTO): "done" | "seen" =>
    unreadAtArchive.has(t.id) || (!!t.view?.seenAt && !!t.activityAt && t.activityAt > t.view.seenAt) ? "done" : "seen";
  // V0.33: messages the mock agent has not read; a running thread reads them after a step.
  const unreadState = new Map<string, string>(); // decision 0048: queued or accepted, as the fixtures say
  const unread = new Map<string, string>(Object.entries(events).flatMap(([tid, list]) => {
    const st = new Map<string, string>();
    for (const e of list) if (e.type === "message.state") st.set(String((e.data as { id?: string })?.id), String((e.data as { state?: string })?.state));
    for (const [mid, v] of st) unreadState.set(mid, v);
    return [...st].filter(([, v]) => v === "queued" || v === "sent" || v === "accepted").map(([mid]) => [mid, tid] as [string, string]);
  }));
  const deliver = (tid: string, text: string, args: Record<string, unknown>, running: boolean) => {
    const id = `m_new${nextId++}`;
    const imgs = Array.isArray(args.images) ? args.images.length : 0;
    emit(tid, "user", { id, text, images: imgs, attachments: attachmentsOf(args), ...(args.from === "view" ? { from: "view" } : {}) });
    if (!running) {
      emit(tid, "message.state", { id, state: "read" });
      return id;
    }
    emit(tid, "message.state", { id, state: "queued" });
    unread.set(id, tid);
    const th = threads.get(tid);
    if (th) put(th, {});
    setTimeout(() => {
      if (unread.delete(id)) {
        emit(tid, "message.state", { id, state: "read" });
        const t2 = threads.get(tid);
        if (t2) put(t2, {});
      }
    }, 6000);
    return id;
  };
  const runFor = (id: string, reply: string) => {
    const t = threads.get(id)!;
    put(t, {
      running: true,
      runStartedAt: new Date(clock()).toISOString(),
      activity: "Thinking",
      failure: null,
      attention: { state: "working", section: "working", reason: "" },
      unavailable: { "thread.retry": "Nothing failed", "thread.markUnseen": "A run is going" },
    });
    emit(id, "run.started", {});
    setTimeout(() => {
      const cur = threads.get(id)!;
      if (!cur.running) return;
      emit(id, "msg", assistantText(reply));
      emit(id, "run.ended", { failure: null, interrupted: false, durationMs: 1800 });
      // V0.37: a view thread's run updates its view at the end.
      const live = cur.liveView && cur.live ? { ...cur.live, state: { ...cur.live.state, headline: reply }, headline: reply, updatedAt: new Date(clock()).toISOString(), checkedAt: new Date(clock()).toISOString() } : cur.live;
      put(cur, {
        live,
        running: false,
        activity: "",
        summary: reply,
        activityAt: new Date(clock()).toISOString(),
        decisions: [],
        attention: ended(threads.get(id)!, "done"),
        unavailable: quiet,
      });
    }, 1800);
  };

  const exec = (action: string, t: ThreadDTO | undefined, args: Record<string, unknown>): CommandReply => {
    if (action === "thread.create") {
      const id = `t_new${nextId++}`;
      // V0.42, V0.55: the project's folder, else a fresh scratch folder.
      const pr = args.projectId ? projects.find((x) => x.id === args.projectId) : undefined;
      if (args.projectId && !pr) return { ok: false, error: `no project ${args.projectId}` };
      const slug = String(args.text ?? "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 40) || "thread";
      const cwd = String(args.cwd || pr?.folder || `${MOCK_HOME}/.local/share/fyr/scratch/20261114-093005-${slug}`);
      const nt = base(id, String(args.title || args.text || "New thread").slice(0, 80), clock(), 0, {
        cwd,
        project: pr?.name ?? "",
        projectId: pr?.id,
        profile: String(args.profile ?? "claude"),
        model: String(args.model ?? "claude-opus-5-5"),
        liveView: args.view === true,
        // V0.132: the thread runs on its project's host, else the one the owner picked.
        ...((pr?.host ?? args.host) ? { host: String(pr?.host ?? args.host) } : {}),
      });
      threads.set(id, nt);
      events[id] = [];
      // V0.empty-thread-start: nothing in it, the thread waits idle for its first message.
      const atts = Array.isArray(args.attachments) ? args.attachments : [];
      if (!String(args.text ?? "").trim() && !atts.length) return { ok: true, threadId: id };
      const mid = deliver(id, String(args.text ?? ""), args, false);
      runFor(id, "Started on it. (mock)");
      return { ok: true, threadId: id, result: { messageId: mid } };
    }
    if (action === "project.ruleSuggest") {
      // V0.approval-rule-suggest: Add rule appends the line; Not this closes the offer
      const p = projects.find((x) => x.id === args.id);
      const key = String(args.shape ?? "");
      const tl = p?.ruleTally?.[key];
      const rule = [...threads.values()].flatMap((t) => t.decisions ?? []).find((d) => d.shape?.key === key)?.shape?.rule;
      if (!p || !tl || !rule) return { ok: false, error: "Fyr offers no rule for that here" };
      const closed: "added" | "dismissed" = args.accept ? "added" : "dismissed";
      putProject({ ...p, ruleTally: { ...p.ruleTally, [key]: { ...tl, closed } }, ...(args.accept ? { approvalRules: p.approvalRules ? `${p.approvalRules}\n${rule}` : rule } : {}) });
      return { ok: true };
    }
    if (action === "project.update") {
      const p = projects.find((x) => x.id === args.id);
      if (!p) return { ok: false, error: "No such project" };
      const patch: Partial<Project> = {};
      for (const k of ["name", "color", "icon", "providers", "quiet", "quietNow", "quietLift", "priority", "agentSettle", "toolApproval", "approvalRules"] as const) if (k in args) (patch as Record<string, unknown>)[k] = args[k] ?? undefined;
      if ("providers" in args) {
        // As the host sends it (V0.providers-one-form): the top-level default is the first Primary entry.
        const first = patch.providers?.primary?.[0];
        patch.profile = first?.profile;
        patch.model = first?.model;
        patch.effort = first?.effort;
      }
      if ("groupId" in args) {
        patch.groupId = args.groupId ? String(args.groupId) : undefined;
        patch.groupAt = new Date(clock()).toISOString();
        if (!patch.groupId) {
          patch.own = undefined;
          patch.ownProviders = undefined;
        }
      }
      const nextGroupId = "groupId" in patch ? patch.groupId : p.groupId;
      const own = { ...(patch.own ?? p.own) };
      let ownProviders = "ownProviders" in patch ? patch.ownProviders : p.ownProviders;
      if (nextGroupId) {
        if ("quiet" in args) own.quiet = true;
        if ("priority" in args) own.priority = true;
        if ("agentSettle" in args) own.agentSettle = true;
        if ("toolApproval" in args) own.toolApproval = true;
        if ("providers" in args) ownProviders = true;
      }
      if ("own" in args) {
        if (!args.own) {
          own.quiet = own.priority = own.agentSettle = own.toolApproval = false;
        } else if (typeof args.own === "object") {
          Object.assign(own, args.own);
        }
      }
      if ("ownProviders" in args) ownProviders = !!args.ownProviders;
      if ("reset" in args && args.reset) {
        const list = Array.isArray(args.reset) ? args.reset.map(String) : [String(args.reset)];
        for (const f of list) {
          if (f === "all" || f === "quiet") (own.quiet = false), (patch.quiet = undefined);
          if (f === "all" || f === "priority") (own.priority = false), (patch.priority = undefined);
          if (f === "all" || f === "agentSettle") (own.agentSettle = false), (patch.agentSettle = undefined);
          if (f === "all" || f === "toolApproval") (own.toolApproval = false), (patch.toolApproval = undefined);
          if (f === "all" || f === "providers") (ownProviders = false), (patch.providers = undefined), (patch.profile = undefined), (patch.model = undefined), (patch.effort = undefined);
        }
      }
      patch.own = own.quiet || own.priority || own.agentSettle || own.toolApproval ? own : undefined;
      patch.ownProviders = ownProviders || undefined;
      // V0.116: a changed value is the owner's; the image's upload or remove too.
      const by = { ...p.by };
      for (const k of ["name", "color"] as const) if (k in args && args[k] !== p[k]) by[k] = "owner";
      if ("image" in args) (patch.image = args.image ? String(args.image) : undefined), (by.image = "owner");
      patch.by = by;
      if ("folder" in args) patch.folder = args.folder ? expand(String(args.folder)) : undefined;
      if (args.quietNow && !("quietLift" in args)) patch.quietLift = undefined; // V0.quiet-lift: quiet by hand ends a lift
      const np = putProject({ ...p, ...patch });
      // V0.46: the threads carry the project's quietUntil, so they change with it.
      if ("quiet" in args || "quietNow" in args || "quietLift" in args) for (const t of threads.values()) if (projectIdFor(t) === np.id) setTimeout(() => sub?.thread(dtoOf(t)), fast(40));
      return { ok: true };
    }
    if (action === "action.run") {
      // V0.60: a press; a script ends ok a moment later with a line of output.
      if (!t) return { ok: false, error: "no thread" };
      const on = String(args.on ?? "");
      const ch = t.changes?.find((c) => c.id === on);
      const offers = ch ? ch.offers : on === "view" ? t.live?.offers : t.offers;
      const o = offers?.find((x) => x.id === args.action);
      if (!o) return { ok: false, error: `no action ${args.action}` };
      if (o.digest !== args.digest) return { ok: false, error: "The action changed since you saw it; look at it again." };
      // V0.run-card-keeps-run (2): as on the host, a succeeded run request runs again only after its confirmation.
      const prev = [...((ch ? ch.runs : on === "view" ? t.live?.runs : t.runs) ?? [])].reverse().find((r) => r.action === o.id);
      if (o.request && prev && !prev.running && prev.ok && args.again !== true) return { ok: false, error: "It already succeeded; press Run again on its card and confirm" };
      if (o.run === "script" || o.run === "fyr") {
        const at = new Date(clock()).toISOString();
        const run = { action: o.id, label: o.label, by: "owner", at, running: true, ok: false };
        type Runs = NonNullable<ThreadDTO["runs"]>;
        // #31: a change, the live view and the thread each hold their runs.
        const withRuns = (cur: ThreadDTO, f: (rs: Runs | undefined) => Runs): Partial<ThreadDTO> =>
          ch ? { changes: cur.changes!.map((c) => (c.id === ch.id ? { ...c, runs: f(c.runs) } : c)) } : on === "view" ? { live: { ...cur.live, runs: f(cur.live?.runs) } } : { runs: f(cur.runs) };
        // V0.mock-contract: a Run the agent asked for leaves Needs you when the owner presses it, as on the host; another
        // request that has not run keeps the thread there.
        const next = o.request && t.attention.word === "Run" && !ch && on !== "view"
          ? (t.offers ?? []).find((x) => x.request && !x.optional && x.id !== o.id && !(t.runs ?? []).some((r) => r.action === x.id))
          : null;
        const need: Partial<ThreadDTO> = !o.request || t.attention.word !== "Run" || ch || on === "view" ? {}
          : next ? { attention: { ...t.attention, reason: `Run: ${next.why ?? ""}`, subject: next.why } }
          : t.decisions?.length ? {} : { attention: { state: "waiting", section: "working", reason: `Waiting for command: ${o.why ?? ""}` } }; // V0.waiting-for-command
        put(t, { ...withRuns(t, (rs) => [...(rs ?? []), run]), ...need });
        setTimeout(() => {
          const cur = threads.get(t.id)!;
          const done = { ...run, running: false, ok: true, output: `$ ${(o.argv ?? [o.effect]).join(" ")}\nok (mock)`, endedAt: new Date(clock()).toISOString() };
          // V0.waiting-for-command: the end of the command ends the wait.
          const ends: Partial<ThreadDTO> = o.request && cur.attention.state === "waiting" ? { attention: ended(cur, readState(cur)) } : {};
          put(cur, { ...withRuns(cur, (rs) => (rs ?? []).map((r) => (r === run || (r.action === run.action && r.running) ? done : r))), ...ends });
          // V0.mock-contract: the end of a run the agent asked for tells the agent, which takes a turn, as on the host.
          if (o.request && !cur.running) runFor(t.id, "The command ran; going on. (mock)");
        }, 1200);
      }
      return { ok: true, result: { on, action: o.id } };
    }
    if (action === "project.archive" || action === "project.unarchive") {
      // V0.project-archive: as internal/core/projectarchive.go: a thread that works or asks refuses the archive.
      const p = projects.find((x) => x.id === args.id);
      if (!p) return { ok: false, error: `no project ${args.id}` };
      const on = action === "project.archive";
      if (!!p.archivedAt === on) return { ok: true, result: { id: p.id, kept: true } };
      const mine = [...threads.values()].filter((t) => projectIdFor(t) === p.id);
      if (on)
        for (const t of mine) {
          if (t.archivedAt || t.shelvedAt) continue;
          const name = t.title || t.id;
          if (t.running || [...unread.values()].includes(t.id)) return { ok: false, error: `“${name}” is working: stop its run or wait for it first` };
          if (t.decisions?.length) return { ok: false, error: `“${name}” has an open question: answer it first` };
        }
      const at = new Date(clock()).toISOString();
      for (const t of mine) if (on ? !t.archivedAt && !t.shelvedAt : t.shelvedAt) put(t, { shelvedAt: on ? at : null });
      putProject({ ...p, archivedAt: on ? at : undefined });
      return { ok: true, result: { id: p.id } };
    }
    if (action === "project.setupRun") {
      // V0.116: Set up automatically: a thread in the project's folder; the mock agent sets nothing.
      const p = projects.find((x) => x.id === args.id);
      if (!p) return { ok: false, error: `no project ${args.id}` };
      if (!p.folder) return { ok: false, error: "a project needs a folder to be set up" };
      putProject({ ...p, setup: { at: new Date(clock()).toISOString(), thread: "t_setup" } });
      return { ok: true, result: { id: p.id, thread: "t_setup" } };
    }
    if (action === "project.link") {
      const p = projects.find((x) => x.id === args.id);
      if (!p) return { ok: false, error: `no project ${args.id}` };
      putProject({ ...p, link: args.link ? String(args.link) : undefined });
      return { ok: true, result: { id: p.id } };
    }
    if (action === "project.delete") {
      const p = projects.find((x) => x.id === args.id);
      if (!p) return { ok: false, error: `no project ${args.id}` };
      projects = projects.filter((x) => x.id !== p.id);
      setTimeout(() => sub?.project?.({ id: p.id, deleted: true } as Project), fast(30));
      for (const t of threads.values()) if (projectIdFor(t) === p.id) put(t, { projectId: undefined, project: "" });
      return { ok: true, result: { id: p.id } };
    }
    if (action === "project.create") {
      const name = String(args.name ?? "").trim();
      if (!name) return { ok: false, error: "A project needs a name" };
      const folder = args.folder ? expand(String(args.folder)) : undefined;
      const ft = args.threadId ? threads.get(String(args.threadId)) : undefined;
      if (args.threadId && !ft) return { ok: false, error: `no thread ${args.threadId}` };
      const groupId = typeof args.groupId === "string" && args.groupId ? args.groupId : undefined;
      const p = putProject({ id: `p_new${nextId++}`, name, folder, ...(groupId ? { groupId, groupAt: new Date(clock()).toISOString() } : {}), threads: ft ? 1 : 0, lastUsed: new Date(clock()).toISOString(), ...(typeof args.host === "string" && args.host ? { host: args.host } : {}) }); // V0.132
      if (ft) put(ft, { projectId: p.id, project: p.name });
      return { ok: true, result: { id: p.id } };
    }
    if (action === "host.deployNow") {
      // V0.83: the drain stops and the mock host switches; a real one restarts here.
      const d = mockDeploy();
      if (d?.phase !== "drain") return { ok: false, error: "No update is waiting for running threads" };
      setTimeout(() => sub?.deploy?.({ ...d, phase: "switch", blocking: undefined, work: undefined, at: new Date().toISOString() }), fast(30));
      return { ok: true };
    }
    if (!t) return { ok: false, error: "No such thread" };
    const reason = t.unavailable?.[action];
    if (reason) return { ok: false, error: reason };
    const idle = (state: ThreadDTO["attention"]["state"], section: ThreadDTO["attention"]["section"], extra: Partial<ThreadDTO> = {}) =>
      put(t, { attention: section === "seen" ? ended(t, state) : { state, section, reason: "" }, ...extra });
    switch (action) {
      case "thread.send": {
        deliver(t.id, String(args.text ?? ""), args, t.running);
        if (!t.running) runFor(t.id, "Got it. Working on that now. (mock reply)");
        break;
      }
      case "thread.cancelMessage": {
        const mid = String(args.messageId ?? "");
        if (unread.get(mid) !== t.id) return { ok: false, error: "The agent has already read this message" };
        unread.delete(mid);
        emit(t.id, "message.state", { id: mid, state: "cancelled" });
        put(t, {});
        break;
      }
      case "thread.answer": {
        if (MOCK_ELSEWHERE === "press" && t.id === "t_effect") {
          endElsewhere(t, "MERGED");
          return { ok: false, error: "Nothing to answer" };
        }
        if (MOCK_REFUSE === t.id) return { ok: false, error: "The PR has a new commit since you saw it" };
        const d = t.decisions?.find((x) => x.id === args.decisionId);
        // V0.ask-cancel: a question the owner skipped is named, not answered.
        const pairs = [...Object.entries((args.answers as Record<string, string>) ?? {}).map(([q, a]) => `${q} → ${a}`)];
        for (const q of (args.skipped as string[] | undefined) ?? []) pairs.push(`${q} → (skipped)`);
        const ans = pairs.length ? pairs.join("\n") : args.allow ? "Allowed" : "Denied";
        emit(t.id, "decision.closed", { id: args.decisionId, answer: ans, ...((args.skipped as string[] | undefined)?.length ? { skipped: args.skipped } : {}) });
        if (d?.kind === "effect" && args.allow) emit(t.id, "effect.result", { action: d.effect?.action, ok: true, text: "Merged #4170 with squash." });
        // V0.101: an answered or declined ask leaves Needs you. V0.mock-contract: as on the host, the answer reads the
        // thread and the agent's turn starts a moment later, when it takes the answer.
        const left = (t.decisions ?? []).filter((x) => x.id !== args.decisionId);
        put(t, {
          decisions: left,
          changes: (t.changes ?? []).map((x) => (x.need?.ask && x.need.ask === args.decisionId ? { ...x, need: undefined } : x)),
          ...(left.length ? {} : { attention: ended(t, "seen"), view: { ...t.view, seenAt: new Date(clock()).toISOString() } }),
        });
        setTimeout(() => runFor(t.id, "Thanks, continuing with that answer. (mock)"), 100);
        break;
      }
      case "thread.cancelAsk": {
        // V0.ask-cancel: the card closes without an answer, and the agent hears it.
        const d = t.decisions?.find((x) => x.id === args.decisionId);
        emit(t.id, "decision.closed", { id: args.decisionId, answer: (d?.questions ?? []).map((q) => q.question).join("\n"), cancelled: true, asked: true });
        put(t, { decisions: (t.decisions ?? []).filter((x) => x.id !== args.decisionId), attention: ended(t, "seen") });
        runFor(t.id, "Understood, I'll go on without an answer. (mock)");
        break;
      }
      case "thread.interrupt":
        emit(t.id, "run.ended", { failure: null, interrupted: true, durationMs: 100 });
        idle("seen", "seen", { running: false, activity: "", unavailable: quiet });
        break;
      case "thread.retry":
        runFor(t.id, "Retried, and it worked this time. (mock)");
        break;
      case "thread.dismiss":
        idle("seen", "seen", { failure: null });
        break;
      // V0.104: the owner's pin; snooze, settle and archive drop it.
      case "thread.pin":
        put(t, { pinnedAt: new Date(clock()).toISOString() });
        break;
      case "thread.unpin":
        put(t, { pinnedAt: null });
        break;
      case "thread.settle":
        if (args.now && t.pinnedAt) return { ok: false, error: "A pinned thread settles only by its own Settle" }; // V0.162
        if (args.now && t.running) return { ok: false, error: "A running thread settles only by its own Settle" }; // V0.203
        idle("settled", "settled", { settledAt: new Date(clock()).toISOString(), pinnedAt: null, settleWhenDone: false });
        break;
      case "thread.hold": // V0.hold-and-stopped
        put(t, { hold: { at: new Date(clock()).toISOString(), by: "owner" }, settledAt: null, attention: { state: "waiting", section: "working", group: "hold", kind: "hold", reason: "On hold" } });
        break;
      case "thread.resume":
        if (!t.hold) return { ok: false, error: "Not on hold" };
        put(t, { hold: null });
        runFor(t.id, "Went on from where I stopped. (mock)");
        break;
      case "thread.cancelWait": // V0.waits-strip
        put(t, { waits: (t.waits ?? []).filter((w) => w.rule !== args.rule), wakes: (t.wakes ?? []).filter((w) => w.rule !== args.rule) });
        break;
      case "thread.snoozeUntilWait": { // V0.snooze-every-wait: a wait on a time to that time, any other at most 24 h
        const w = (t.waits ?? []).find((x) => x.rule === args.rule);
        if (!w) return { ok: false, error: `no wait "${String(args.rule)}" on this thread` };
        const until = w.at ?? new Date(clock() + 24 * 3600_000).toISOString();
        put(t, { attention: { state: "snoozed", section: "snoozed", reason: w.at ? `until ${until}` : "until the wait ends" }, view: { seenAt: null, snoozeUntil: until, snoozeWait: w.at ? undefined : w.text }, pinnedAt: null });
        break;
      }
      case "thread.cancelWake": // V0.wakeups-via-watch
        put(t, { wakes: (t.wakes ?? []).filter((w) => w.rule !== args.rule) });
        break;
      case "thread.wakeOnQuota": { // V0.quota-reset-wake
        const win = String(args.window || "5 h");
        const at = new Date(clock() + 2 * 3600_000).toISOString();
        const rule = `w_q_${Date.now()}`;
        const prev = (t.wakes ?? []).filter((w) => w.window !== win);
        put(t, { failure: null, wakes: [...prev, { rule, at, provider: t.profile, window: win, by: "owner" }] });
        break;
      }
      case "thread.settleWhenDone": // V0.203
        put(t, { settleWhenDone: true });
        break;
      case "thread.unsettle":
        idle("seen", "seen", { settledAt: null, settleWhenDone: false });
        break;
      case "thread.snooze":
        idle("snoozed", "snoozed", { view: { snoozeUntil: String(args.until) }, pinnedAt: null });
        break;
      case "thread.snoozeWhenDone": // V0.185
        if (!t.running) return { ok: false, error: "Nothing is working" };
        put(t, { attention: { state: "snoozed", section: "snoozed", reason: "until work is done" }, view: { seenAt: null, snoozeUntil: new Date(clock() + 24 * 3600_000).toISOString(), snoozeWhenDone: true }, pinnedAt: null });
        break;
      case "thread.unsnooze":
        idle("seen", "seen", { view: { snoozeUntil: null } });
        break;
      case "thread.archive":
        // V0.mock-contract: an archive does not read the thread; Unarchive brings back an Unread one Unread.
        if (t.attention.state === "done") unreadAtArchive.add(t.id);
        idle("archived", "archived", { archivedAt: new Date(clock()).toISOString(), pinnedAt: null });
        break;
      case "thread.unarchive": {
        const st = readState(t);
        unreadAtArchive.delete(t.id);
        idle(st, "seen", { archivedAt: null });
        break;
      }
      case "thread.markSeen":
        if (t.attention.state === "done") idle("seen", "seen", { view: { seenAt: new Date(clock()).toISOString() } });
        break;
      case "thread.markUnseen":
        idle("done", "seen"); // V0.101, V0.189: as the host sends it; the client shows it in Unread
        break;
      case "thread.changesSeen":
        break; // V0.65: the mock keeps its fixed look, so every visit shows the same "new since"
      case "thread.fileViewed":
        if (args.viewed === true) mockViewed.set(`${t.id}:${String(args.path)}`, String(args.blob ?? ""));
        else mockViewed.delete(`${t.id}:${String(args.path)}`);
        break;
      case "thread.rename":
        put(t, { title: String(args.title ?? t.title) });
        break;
      case "thread.noGoalOffer":
        put(t, { noGoalOffer: true });
        break;
      case "thread.regenerateTitle":
        // V0.108: the host asks a model; the mock answers at once with a fixed title.
        put(t, { title: "Title written from the conversation" });
        break;
      case "thread.setProject": {
        if (args.projectId === "") {
          // V0.30: No project, by hand.
          put(t, { projectId: "", project: "" });
          break;
        }
        const p = projects.find((x) => x.id === args.projectId);
        if (!p) return { ok: false, error: "No such project" };
        put(t, { projectId: p.id, project: p.name });
        break;
      }
      case "thread.setView":
        put(t, { liveView: args.on === true });
        break;
      case "thread.setModel":
        put(t, { model: String(args.model ?? t.model), ...(args.effort !== undefined ? { effort: String(args.effort) } : {}) });
        break;
      case "change.end": {
        // V0.72: the owner ends a change; its actions go.
        const c = (t.changes ?? []).find((x) => x.id === args.change || x.key === args.change);
        if (!c) return { ok: false, error: `no change ${String(args.change)}` };
        if (c.phase === "abandoned" || c.phase === "reverted") return { ok: false, error: `"${c.title}" is already ${c.phase}` };
        const phase = args.phase === "reverted" ? "reverted" : "abandoned";
        const label = String(args.reason ?? "").trim() || undefined;
        put(t, { changes: (t.changes ?? []).map((x) => (x === c ? { ...x, phase, phaseBy: "owner" as const, label, offers: [], need: undefined, done: { at: new Date(clock()).toISOString(), by: "owner" as const, reason: phase }, updatedAt: new Date(clock()).toISOString() } : x)) });
        break;
      }
      case "change.done": {
        // V0.98 (4): the owner's Done; the change leaves the board.
        const c = (t.changes ?? []).find((x) => x.id === args.change || x.key === args.change);
        if (!c) return { ok: false, error: `no change ${String(args.change)}` };
        if (c.done) return { ok: false, error: `"${c.title}" is already done` };
        const at = new Date(clock()).toISOString();
        put(t, { changes: (t.changes ?? []).map((x) => (x === c ? { ...x, done: { at, by: "owner" as const, reason: "done" }, need: undefined, updatedAt: at } : x)) });
        break;
      }
      case "change.park":
      case "change.unpark": {
        // V0.84: Not now and its Undo; the host keeps a fingerprint of what the owner saw.
        const c = (t.changes ?? []).find((x) => x.id === args.change || x.key === args.change);
        if (!c) return { ok: false, error: `no change ${String(args.change)}` };
        const parked = action === "change.park" ? { at: new Date(clock()).toISOString(), seen: "mock" } : undefined;
        // V0.101: the host leaves a parked change out of Needs you until its head changes.
        if (action === "change.park" && c.need) parkedNeeds.set(c.id, c.need);
        const need = action === "change.park" ? undefined : (c.need ?? parkedNeeds.get(c.id));
        put(t, { changes: (t.changes ?? []).map((x) => (x === c ? { ...x, parked, need } : x)) });
        break;
      }
      case "change.refresh": {
        // V0.101: Refresh now reads GitHub and git now; the mock reads the PR as checked now.
        const c = (t.changes ?? []).find((x) => x.id === args.change || x.key === args.change);
        if (!c) return { ok: false, error: `no change ${String(args.change)}` };
        if (MOCK_ELSEWHERE && MOCK_ELSEWHERE !== "press" && c.id === "c_effect" && c.pr?.state === "OPEN") {
          endElsewhere(t, MOCK_ELSEWHERE === "closed" ? "CLOSED" : "MERGED");
          break;
        }
        const at = new Date(clock()).toISOString();
        put(t, { changes: (t.changes ?? []).map((x) => (x === c && x.pr ? { ...x, pr: { ...x.pr, checkedAt: at } } : x)) });
        break;
      }
      case "thread.dismissPR": {
        const targetUrl = typeof args.pr === "string" ? args.pr : t.pr?.url;
        const ch = (t.changes ?? []).find((c) => c.pr?.url === targetUrl && !c.dismissed);
        const pr = ch?.pr ?? (t.pr?.url === targetUrl ? t.pr : null);
        if (!pr || (pr.state ?? "OPEN") === "OPEN") return { ok: false, error: "The PR is still open" };
        const changes = (t.changes ?? []).map((c) => (c === ch ? { ...c, dismissed: true } : c));
        const nextMain = t.pr?.url === pr.url ? (changes.find((c) => c.pr && !c.dismissed && (c.pr.state ?? "OPEN") === "OPEN")?.pr ?? changes.find((c) => c.pr && !c.dismissed)?.pr ?? null) : t.pr;
        put(t, { pr: nextMain, changes });
        break;
      }
      // V0.43: the owner's PR actions report as an effect.result by the owner.
      case "pr.merge": {
        const targetUrl = typeof args.pr === "string" ? args.pr : t.pr?.url;
        const ch = (t.changes ?? []).find((c) => c.pr?.url === targetUrl);
        const pr = ch?.pr ?? (t.pr?.url === targetUrl ? t.pr : t.pr);
        if (!pr || (pr.state ?? "OPEN") !== "OPEN") return { ok: false, error: "The PR is not open" };
        setTimeout(() => {
          emit(t.id, "effect.result", { action: "pr.merge", by: "owner", ok: true, text: `You merged #${pr.number} (${String(args.method ?? "squash")}).\n\n✓ Merged pull request ${pr.repo}#${pr.number}` });
          const merged = { ...pr, state: "MERGED" };
          const changes = (t.changes ?? []).map((c) => (c.pr?.url === pr.url ? { ...c, pr: merged, phase: "landed" as const } : c));
          put(t, { ...(t.pr?.url === pr.url ? { pr: merged } : {}), changes });
        }, fast(600, 15));
        break;
      }
      case "pr.rerunFailed": {
        const targetUrl = typeof args.pr === "string" ? args.pr : t.pr?.url;
        const ch = (t.changes ?? []).find((c) => c.pr?.url === targetUrl);
        const pr = ch?.pr ?? t.pr;
        if (!pr || (pr.state ?? "OPEN") !== "OPEN") return { ok: false, error: "The PR is not open" };
        const n = pr.number;
        setTimeout(() => emit(t.id, "effect.result", { action: "pr.rerunFailed", by: "owner", ok: true, text: `You re-ran the failed checks of #${n}.\n\nRe-ran 1 failed workflow run of 9c1e0b7: CI.` }), fast(400, 15));
        break;
      }
      case "thread.handover": {
        // V0.45: the mock hands over at once, with full history.
        const to = String(args.profile ?? "");
        if (!to || to === t.profile) return { ok: false, error: "Pick another profile" };
        const from = t.profile;
        put(t, { profile: to, model: String(args.model ?? ""), ...(args.effort !== undefined ? { effort: String(args.effort) } : {}) });
        emit(t.id, "handover", { from, to, model: args.model ?? "", rung: "resume" });
        break;
      }
      default:
        return { ok: false, error: `Unknown action ${action}` };
    }
    return { ok: true, threadId: t.id };
  };

  return {
    buildId: "mock",
    state() {
      return {
        now: new Date(clock()).toISOString(),
        host: "desk",
        hostId: "F7QK-2M9X-AB34-CD56",
        machine: "laptop", // V0.170
        user: "owner",
        buildId: "mock",
        deploy: mockDeploy(),
        threads: [...threads.values()].map(dtoOf),
        ...(MOCK_HOSTS ? { hosts: mockHosts(clock(), mockLabTrusted) } : {}),
        actions: [
          { name: "thread.settle", label: "Settle", key: "e", bulk: true },
          { name: "thread.settleWhenDone", label: "Settle when done" },
          { name: "thread.snooze", label: "Snooze", key: "s" },
          { name: "thread.snoozeWhenDone", label: "Snooze until work is done" },
          { name: "thread.archive", label: "Archive", key: "#" },
        ],
        profiles: mockLinked("desk", [
          { id: "claude", name: "Claude", color: "#d97757", models: ["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5"], defaultModel: "claude-opus-5-5", defaultEffort: "high",
            modelCaps: [{ id: "claude-opus-5-5", efforts: ["low", "medium", "high", "xhigh", "max"] }, { id: "claude-sonnet-5-5", efforts: ["low", "medium", "high", "xhigh", "max"] }, { id: "claude-haiku-5" }] },
          { id: "work", name: "Claude (work account)", color: "#2f6fb0", models: ["claude-sonnet-5-5"], defaultModel: "claude-sonnet-5-5" },
          ...MANY_PROVIDERS,
        ]),
        projects: projects.map(withQuiet),
      } as MockState;
    },
    subscribe(h) {
      sub = h;
    },
    command(commandId, action, threadId, args) {
      const prev = replies.get(commandId);
      if (prev) return prev;
      const r = exec(action, threadId ? threads.get(threadId) : undefined, args);
      replies.set(commandId, r);
      return r;
    },
    prDetail(threadId, prUrl) {
      return mockPrDetail(threads.get(threadId), clock(), prUrl);
    },
    seed(ts, ps) {
      projects = [...projects.filter((p) => !ps.some((x) => x.id === p.id)), ...ps];
      for (const t of ts) {
        threads.set(t.id, t);
        events[t.id] ??= [];
      }
    },
    events(threadId, after, limit) {
      const list = events[threadId] ?? [];
      if (after > 0) return list.filter((e) => e.seq > after).slice(0, limit);
      return list.slice(-limit);
    },
    fsList(path) {
      const p = expand(path);
      if (!(p === MOCK_HOME || p.startsWith(MOCK_HOME + "/")) || !tree.dirs.has(p)) throw new Error(`outside the home folder: no folder ${path}`);
      const dirs = [...tree.dirs].filter((d) => d.slice(0, d.lastIndexOf("/")) === p).sort((a, b) => a.toLowerCase().localeCompare(b.toLowerCase())).map(dirOf);
      return { path: p, parent: p === MOCK_HOME ? "" : p.slice(0, p.lastIndexOf("/")), dirs };
    },
    fsRecent() {
      const seen = new Set<string>();
      return [...threads.values()]
        .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))
        .map((t) => t.cwd)
        .filter((c) => tree.dirs.has(c) && !seen.has(c) && !!seen.add(c))
        .slice(0, 30)
        .map(dirOf);
    },
    fsRepos() {
      return [...tree.repos].filter((r) => tree.dirs.has(r)).sort().map(dirOf);
    },
    fsMkdir(parent, name) {
      const p = expand(parent);
      const n = name.trim();
      if (!tree.dirs.has(p)) throw new Error(`outside the home folder: no folder ${parent}`);
      if (!n || n.includes("/") || n === "." || n === "..") throw new Error("a folder name cannot be empty or contain /");
      if (tree.dirs.has(`${p}/${n}`)) throw new Error(`${p}/${n} already exists`);
      tree.dirs.add(`${p}/${n}`);
      return `${p}/${n}`;
    },
    pushKey() {
      return MOCK_VAPID_KEY;
    },
    pushSubscribe(subscription, device) {
      if (!subscription?.endpoint) return { ok: false, error: "subscription.endpoint is required" };
      subs.set(subscription.endpoint, { endpoint: subscription.endpoint, device });
      return { ok: true };
    },
    pushUnsubscribe(endpoint) {
      subs.delete(endpoint);
      return { ok: true };
    },
    pushTest() {
      return subs.size ? { ok: true } : { ok: false, error: "No device has notifications on" };
    },
    putAttachment(name, mediaType, size) {
      const id = `a_${fileSeq++}`;
      files.set(id, { id, name, mediaType, size });
      return { id, name, size, mediaType, path: `/home/owner/.local/share/fyr/attachments/${id}/${name}` };
    },
    pushSubscriptions() {
      return [...subs.values()];
    },
  };
}

// V0.46: ?quiet=<projectId> (read once at load, like ?deploy).
/** V0.runs-on-sheet, ?manyprov=1: many providers with long names, one that needs setup. */
const MANY_PROVIDERS = mockParam("manyprov") !== "1" ? [] : [
  { id: "needslogin", name: "Claude (acme)", color: "#2f6fb0", models: ["claude-opus-5-5"], unavailable: "Needs a login." },
  ...["Acme Platform Infrastructure shared inference endpoint (eu-north)", "OpenRouter for the acme research team", "Z.ai", "Antigravity", "pi with the ChatGPT plan", "Self-hosted gateway"].map((name, i) => ({
    id: `many${i}`, name, color: "#5b6bd6", models: ["acme-research-long-context-instruct-preview-2026-11-30", "glm-5", "glm-4.6"], defaultModel: "acme-research-long-context-instruct-preview-2026-11-30",
    modelCaps: [{ id: "acme-research-long-context-instruct-preview-2026-11-30", efforts: ["low", "high"] }],
  })),
];
const MOCK_QUIET = mockParam("quiet");
const MOCK_LIFT = mockParam("lift") === "1";
// V0.project-archive: ?archived=<projectId> (read once at load).
const MOCK_ARCHIVED = mockParam("archived");
// V0.home-next-decision: ?calm=1 (read once at load).
const MOCK_CALM = mockParam("calm") === "1";
// V0.merge-brief: &brief=low or &brief=high puts an agent's brief and Fyr's read of the PR on t_effect's merge ask.
const MOCK_BRIEF = mockParam("brief");
// V0.round-merges: &merges=<n> gives t_effect n - 1 siblings with a low-risk merge ask each (the second with pictures);
// &refuse=<threadId>: the host refuses the answer to that thread.
const MOCK_REFUSE = mockParam("refuse");
const MOCK_MERGES = Math.min(Number(mockParam("merges")) || 0, 9);
// V0.github-merge-recheck: &scope=workflow puts a workflow-scope PR and change on t_effect's merge ask.
const MOCK_SCOPE = mockParam("scope");
/** V0.merged-card-goes: t_effect's PR ends on GitHub, unknown to the page. &elsewhere=merged or closed: the next read
 *  (change.refresh) finds it; =seen: merged, and the host's last read is old, so opening the card reads it; =press: the
 *  host learns it as the owner presses Merge. */
const MOCK_ELSEWHERE = mockParam("elsewhere");

/** V0.app-state-renders: &many=200 pads the inbox to that many open threads (not settled, snoozed or archived) with
 *  copies of the fixture's, for the render count. */
const MOCK_MANY = Math.min(Number(mockParam("many")) || 0, 2000);
/** V0.fast-thread-switch: &tall=<n> gives the padded threads timelines of n events; &load=<per s> sends that many live
 *  updates a second as a busy host's stream does (a thread's activity, and an agent's message on a padded thread). */
const MOCK_TALL = Math.min(Number(mockParam("tall")) || 0, 5000);
const MOCK_LOAD = Math.min(Number(mockParam("load")) || 0, 500);

/** SPEC 0.5 V0.79: the agent's commands and skills, as a host serves them for any thread or folder. */
export const MOCK_COMMANDS: SlashCommand[] = [
  { name: "compact", description: "Clear the conversation history but keep a summary in context", argumentHint: "<optional custom summarization instructions>" },
  { name: "context", description: "Show the current context usage" },
  { name: "init", description: "Write a CLAUDE.md file with the codebase's documentation" },
  { name: "pr-comments", description: "Get the comments of a GitHub pull request" },
  { name: "review", description: "Review a pull request", argumentHint: "<pr-number>" },
  { name: "security-review", description: "Complete a security review of the pending changes on the current branch" },
  { name: "research", description: "Research a problem in parallel via web docs, web search, and codebase exploration", argumentHint: "<question>" },
  { name: "handover", description: "Session wrap-up: document state for resumption or handoff" },
  { name: "dev:check", description: "The repo's single local gate: tests, typecheck, lint and format by repo type" },
  { name: "dev:review", description: "Pre-PR review gate: one pass for correctness bugs and security only" },
];

/** V0.merge-brief: t_effect's merge ask with a brief: "low" is the one-line card; "high" has before/after pairs and a
 *  hunk, open for its risk. */
function withBrief(t: ThreadDTO, level: string): ThreadDTO {
  if (t.id !== "t_effect") return t;
  const facts = { head: "4f1c2a9", files: 6, additions: 148, deletions: 31, kinds: ["ui", "tests", "code"], sensitive: level === "high" ? ["web/src/auth-session.ts"] : [] };
  const brief =
    level === "high"
      ? {
          what: "The search field keeps what you typed when the list reloads",
          risk: "high",
          riskWhy: "it changes when the session token is read",
          verified: ["make test", "the app locally on desktop and phone", "a reload with text in the field"],
          lookAt: [
            {
              file: "web/src/auth-session.ts",
              lines: "40-52",
              why: "the token is now read once per load",
              hunk: "@@ -40,6 +40,9 @@ export function session() {\n   const s = store();\n-  const token = s.read(\"token\");\n+  // read once: a reload must not drop the field's text\n+  const token = cached ?? s.read(\"token\");\n+  cached = token;\n   return token;\n }",
            },
          ],
          evidence: [
            { attachment: "pv_desk", label: "before", pair: "desktop", source: "agent" },
            { attachment: "pv_desk_after", label: "after", pair: "desktop", source: "agent" },
            { attachment: "pv_phone", label: "before", pair: "phone", source: "agent" },
            { attachment: "pv_phone_after", label: "after", pair: "phone", source: "agent" },
          ],
        }
      : { what: "Search field labels are in Swedish on the changes page", risk: "low", riskWhy: "strings only", verified: ["make test"] };
  return {
    ...t,
    decisions: (t.decisions ?? []).map((d) => (d.effect?.action === "pr.merge" ? { ...d, effect: { ...d.effect, brief, facts } } : d)) as ThreadDTO["decisions"],
  };
}

/** V0.round-merges: the low-risk merges that stand beside t_effect's in its project. */
function siblingMerges(list: ThreadDTO[], n: number): ThreadDTO[] {
  const t = list.find((x) => x.id === "t_effect");
  if (!t) return [];
  const what = ["The empty list says how to add the first listing", "A long address no longer pushes the price off the card", "The date picker opens on the month you last used"];
  const why = ["one new sentence", "one style rule, on two screens", "one default value"];
  return Array.from({ length: Math.max(0, n - 1) }, (_, i) => {
    const num = 4171 + i;
    const url = `https://github.com/acme/web/pull/${num}`;
    const shots = i === 1 ? [{ attachment: "pv_phone", label: "before", pair: "phone", source: "agent" }, { attachment: "pv_phone_after", label: "after", pair: "phone", source: "agent" }] : [];
    return {
      ...t,
      id: `t_effect${i + 2}`,
      title: ["Empty state for listings", "Listing card address", "Date picker default"][i % 3],
      changes: [],
      pr: t.pr ? { ...t.pr, number: num, url } : t.pr,
      decisions: (t.decisions ?? []).map((d) => ({
        ...d,
        id: `${d.id}_${i + 2}`,
        effect: { ...d.effect!, args: { ...d.effect!.args, pr: url, change: undefined }, brief: { what: what[i % 3], risk: "low", riskWhy: why[i % 3], verified: ["make test"], evidence: shots }, facts: { head: "4f1c2a9", files: 2 + i, additions: 14 + i, deletions: 3, kinds: ["ui", "tests"] } },
      })),
    } as ThreadDTO;
  });
}

/** V0.github-merge-recheck: t_effect's merge ask with its PR on a change card, one Fyr cannot merge when `scope` is set. */
function withPrChange(t: ThreadDTO, scope: string | null, checkedAt = t.updatedAt): ThreadDTO {
  if (t.id !== "t_effect" || !t.pr) return t;
  const pr = { ...t.pr, head: "4f1c2a9", ...(scope ? { missingScope: scope } : {}), checkedAt };
  const change: Change = {
    id: "c_effect",
    key: "pr:4170",
    title: t.title,
    kind: "code",
    phase: "review",
    phaseBy: "observed",
    createdAt: t.createdAt,
    updatedAt: t.updatedAt,
    pr,
    need: { cause: "ask", ask: "d_eff", action: "pr.merge", head: "4f1c2a9", text: `Merge #${pr.number}` },
  };
  return {
    ...t,
    pr,
    changes: [change, ...(t.changes ?? [])],
    decisions: (t.decisions ?? []).map((d) =>
      d.effect?.action === "pr.merge" ? { ...d, effect: { ...d.effect, args: { ...(d.effect.args ?? {}), change: "c_effect" } } } : d,
    ) as ThreadDTO["decisions"],
  };
}

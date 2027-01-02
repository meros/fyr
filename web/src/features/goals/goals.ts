// V0.goals-client, V0.workspace-ux (decisions 0050, 0054; SPEC 3.19, 13.4, 13.6b): a workspace as both fronts show it.
// Pure: the wire shape, the row that stands in for a workspace's threads in the inbox, the words on it, what a round
// asks for it, and what its page lists. The host works out every state (internal/core/goalview.go); nothing here is
// an agent's claim or a model's text.

import { currentDecision } from "../../api/decode.ts";
import { needsGroupRank, rowDetail, rowState } from "../inbox/rows.ts";
import { findProject, projectOf, recordOf } from "../projects/projects.ts";
import { hostDisplayName } from "../projects/stacks.ts";
import { afterCondition, changeList, ended, isDone, rowNeed } from "../thread/offers.ts";
import { dockRun } from "../thread/runcard.ts";
import { onHold } from "../snooze-quiet/hold.ts";
import type { HostInfo } from "../hosts/hosts.ts";
import type { WorkspaceGroup } from "../inbox/inbox-order.ts";
import { ref, type HostId } from "../../state/hostid.ts";
import type { Change } from "../../state/types/change.ts";
import type { Project } from "../../state/types/project.ts";
import type { CommandReply } from "../../state/types/state.ts";
import type { Attention, NeedsCode, Thread } from "../../state/types/thread.ts";
import { whenLabel } from "../../ui/format.ts";
import type { Goal, GoalPoint, WorkspaceTryRun } from "./goal-decode.ts";

export * from "./goal-decode.ts";

/** A workspace's id, as a thread's is not: the two share the list, the routes and the open row. */
export const isGoalId = (id: string | null | undefined): boolean => !!id && /(^|\/)goal_[0-9a-z]+$/.test(id);

export const openGoals = (goals: readonly Goal[]): Goal[] => goals.filter((g) => !g.finishedAt);

/** The workspace each thread is in: the open one, else the newest closed one. */
export function goalsByThread(goals: readonly Goal[]): Map<string, Goal> {
  const out = new Map<string, Goal>();
  const rank = (g: Goal) => (g.finishedAt ? Date.parse(g.finishedAt) || 0 : Infinity);
  for (const g of goals)
    for (const id of g.threads) {
      const had = out.get(id);
      if (!had || rank(g) > rank(had)) out.set(id, g);
    }
  return out;
}

const some = (n: number, one: string, many = `${n} ${one}s`): string[] => (n ? [n === 1 ? `1 ${one}` : many] : []);

/** What a workspace needs, in the owner's words: "1 choice, 1 to merge". */
export function goalNeedsText(g: Pick<Goal, "needs" | "offer">): string {
  if (g.offer) return "Ready to close"; // what its threads still offer is to settle, which Close does
  const n = g.needs;
  const to = (k: number, verb: string) => (k ? [`${k} to ${verb}`] : []);
  const parts = [...some(n.answer, "choice"), ...to(n.merge, "merge"), ...to(n.run, "run"), ...to(n.allow, "allow"), ...to(n.unblock, "unblock"), ...to(n.check, "check"), ...to(n.settle, "settle")];
  return parts.join(", ");
}

/** The thread of the workspace that waits for the owner first. */
export function goalFirstNeed(g: Goal, threads: Record<string, Thread>): Thread | undefined {
  return g.threads.flatMap((id) => (threads[id]?.attention.section === "needs" ? [threads[id]] : [])).sort((a, b) => needsGroupRank(a) - needsGroupRank(b))[0];
}

/** V0.workspace-ux (INFORMATION.md Rule 12): subject FIRST, then count ("Style labels · 1 choice, 2 to merge"),
 *  so 360px phone truncation never clips the subject into an orphan count. */
function goalNeedsLine(g: Goal, threads: Record<string, Thread>): string {
  const text = goalNeedsText(g);
  if (!text || g.offer) return text;
  const first = goalFirstNeed(g, threads);
  const check = g.needs.check ? g.points.find((p) => p.check && p.state === "yours")?.text : undefined;
  // An approval's subject is a command line: its action says enough here ("Run command").
  const about = first ? (currentDecision(first)?.kind === "approval" ? rowState(first) : rowDetail(first)) || first.title : check;
  return about ? `${about} · ${text}` : text;
}

/** "4 of 6 done"; empty string when the workspace has no checklist (never "No list yet"). */
export function goalDoneText(g: Pick<Goal, "done" | "points">): string {
  return g.points.length ? `${g.done} of ${g.points.length} done` : "";
}

/** Compact ratio for the 3-line WorkspaceRow ("4/6"), or "" when there is no checklist. */
export function goalDoneShort(g: Pick<Goal, "done" | "points">): string {
  return g.points.length ? `${g.done}/${g.points.length}` : "";
}

/** Deduplicated open changes across a workspace's member threads. */
function workspaceOpenChanges(g: Goal, threads: Record<string, Thread>): Change[] {
  const raw: { c: Change; tid: string }[] = [];
  for (const id of g.threads) {
    const t = threads[id];
    if (!t || t.archivedAt) continue;
    for (const c of changeList(t)) {
      if (ended(c.phase) || isDone(c)) continue;
      raw.push({ c, tid: t.id });
    }
  }
  const followed = new Set(raw.map((x) => x.c.observed).filter((id): id is string => !!id));
  const seen = new Set<string>();
  const out: Change[] = [];
  for (const { c, tid } of raw) {
    if (c.threads && followed.has(c.id)) continue;
    const key = c.threads ? c.id : `${tid}/${c.id}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(c);
  }
  return out;
}

/** Count of local unpushed branches (open working changes without a PR) in a workspace. */
export function workspaceLocalBranches(g: Goal, threads: Record<string, Thread>): number {
  return workspaceOpenChanges(g, threads).filter((c) => c.phase === "working" && !c.pr).length;
}

/** Count of PRs ready to merge in a workspace (plain words, never CI color jargon; excludes CondAfter-blocked changes). */
export function workspaceReadyMerges(g: Goal, threads: Record<string, Thread>): number {
  const seen = new Set<string>();
  for (const c of workspaceOpenChanges(g, threads)) {
    if (afterCondition(c)) continue;
    if (c.ready === "Merge" || c.need?.cause === "ready") {
      seen.add(c.pr?.url?.toLowerCase() ?? c.id);
    }
  }
  return seen.size;
}

/** Ordered display names of projects in scope for this workspace (resolved via Link / host project records). */
export function workspaceProjectNames(g: Goal, threads: Record<string, Thread>, projects: Project[]): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  const add = (name: string | undefined) => {
    if (!name || seen.has(name)) return;
    seen.add(name);
    out.push(name);
  };
  for (const pid of g.projects) {
    const p = findProject(projects, pid) ?? recordOf(projects, pid);
    add(p?.name);
  }
  if (!out.length && g.projectId) {
    const p = findProject(projects, g.projectId) ?? recordOf(projects, g.projectId);
    add(p?.name);
  }
  if (!out.length) {
    const lead = g.lead ? threads[g.lead] : undefined;
    if (lead) add(projectOf(lead, projects)?.name || lead.project || undefined);
    if (!out.length) {
      for (const id of g.threads) {
        const t = threads[id];
        if (t) add(projectOf(t, projects)?.name || t.project || undefined);
      }
    }
  }
  return out;
}

/** True when a workspace's projects (or legacy projectId) include the given canonical/linked project id (decision 0034). */
export function workspaceHasProject(g: Goal, projectId: string, projects: Project[]): boolean {
  const target = findProject(projects, projectId)?.id ?? projectId;
  if (g.projects.length) {
    return g.projects.some((pid) => (findProject(projects, pid)?.id ?? pid) === target);
  }
  if (g.projectId) {
    return (findProject(projects, g.projectId)?.id ?? g.projectId) === target;
  }
  return false;
}

/** V0.workspace-stacks-ui: Live slot text using the friendly host name (INFORMATION.md Rule 3: never hardcoded "laptop").
 *  `compact`: used in narrow header kickers ("Live · 2 new" when stale, "Live on host-a" when current). */
export function workspaceLiveLabel(g: Pick<Goal, "hostId" | "liveSlot">, hosts?: readonly Pick<HostInfo, "id" | "name">[], compact = false): string {
  if (!g.liveSlot) return "";
  const hostName = hostDisplayName(g.hostId, hosts);
  const moved = g.liveSlot.movedBranches ?? 0;
  if (moved > 0) {
    if (compact) return `Live · ${moved} new`;
    return `Live on ${hostName} · ${moved} ${moved === 1 ? "new commit" : "new commits"}`;
  }
  return `Live on ${hostName}`;
}

/** Compact Try button label in workspace header & Changes tab. */
export function tryButtonLabel(g: Pick<Goal, "liveSlot" | "tryRun">): string {
  if (g.tryRun?.running && g.tryRun.kind === "try") return "Trying…";
  const moved = g.liveSlot?.movedBranches ?? 0;
  return moved > 0 ? `Try · ${moved} new` : "Try";
}

/** One-line plain-word summary for a WorkspaceTryRun Disclosure (INFORMATION.md Rules 3 & 7). */
export function tryRunSummary(tr: WorkspaceTryRun, now: number): string {
  const verb = tr.kind === "rollback" ? "Rollback" : "Try";
  if (tr.running) return `${verb} running…`;
  const when = whenLabel(tr.endedAt ?? tr.at, now);
  if (tr.ok) return when ? `${verb} succeeded · ${when}` : `${verb} succeeded`;
  const exit = typeof tr.exit === "number" && tr.exit !== 0 ? ` (exit ${tr.exit})` : "";
  return when ? `${verb} failed${exit} · ${when}` : `${verb} failed${exit}`;
}

/** Structured dirty or conflict error returned by workspace.try (internal/engine/workspace_try.go). */
export interface TryDirtyEntry {
  projectName?: string;
  branch: string;
  threadId?: string;
  changeId?: string;
  dirtyFiles: number;
}

export type TryProblem =
  | { kind: "dirty"; message: string; multiBranch: boolean; dirty: TryDirtyEntry[] }
  | { kind: "conflict"; message: string; project?: string; branchA?: string; branchB?: string; conflictedFiles: string[] }
  | { kind: "error"; message: string };

export function parseTryError(r: CommandReply, hostId: HostId, threads: Record<string, Thread>): TryProblem {
  const msg = r.error || "Try failed.";
  const res = r.result;
  if (res && res.code === "dirty" && Array.isArray(res.dirty)) {
    const dirty: TryDirtyEntry[] = res.dirty
      .filter((x): x is Record<string, unknown> => !!x && typeof x === "object")
      .map((x) => {
        const rawTid = typeof x.threadId === "string" ? x.threadId : "";
        const tid = rawTid ? (threads[rawTid] ? rawTid : ref(hostId, rawTid)) : undefined;
        return {
          ...(typeof x.projectName === "string" && x.projectName ? { projectName: x.projectName } : {}),
          branch: typeof x.branch === "string" ? x.branch : "",
          ...(tid ? { threadId: tid } : {}),
          ...(typeof x.changeId === "string" && x.changeId ? { changeId: x.changeId } : {}),
          dirtyFiles: typeof x.dirtyFiles === "number" ? x.dirtyFiles : 0,
        };
      });
    return { kind: "dirty", message: msg, multiBranch: res.multiBranch === true, dirty };
  }
  if (res && res.code === "conflict") {
    return {
      kind: "conflict",
      message: msg,
      ...(typeof res.project === "string" && res.project ? { project: res.project } : {}),
      ...(typeof res.branchA === "string" && res.branchA ? { branchA: res.branchA } : {}),
      ...(typeof res.branchB === "string" && res.branchB ? { branchB: res.branchB } : {}),
      conflictedFiles: Array.isArray(res.conflictedFiles) ? res.conflictedFiles.filter((f): f is string => typeof f === "string") : [],
    };
  }
  return { kind: "error", message: msg };
}

/** Quiet single-line Row 3 metadata for a workspace without checklist points:
 *  e.g. "acme-wm · acme-bar · Live on host-a", "acme-wm · acme-bar · Live on host-a · 2 new commits",
 *  "acme-wm · acme-bar · 2 ready to merge", or "acme-wm · acme-bar · No threads yet". Plain words only. */
export function workspaceMetaLine(g: Goal, threads: Record<string, Thread>, projects: Project[], hosts?: readonly Pick<HostInfo, "id" | "name">[]): string {
  const names = workspaceProjectNames(g, threads, projects);
  const live = workspaceLiveLabel(g, hosts, false);
  if (live) return [...names, live].filter(Boolean).join(" · ");
  const ready = workspaceReadyMerges(g, threads);
  const local = workspaceLocalBranches(g, threads);
  let tail = "";
  if (!g.threads.length && !g.finishedAt) tail = "No threads yet";
  else if (ready > 0) tail = `${ready} ready to merge`;
  else if (local > 0) tail = local === 1 ? "1 local branch" : `${local} local branches`;
  else if (g.threads.length > 0) tail = g.threads.length === 1 ? "1 thread" : `${g.threads.length} threads`;
  return [...names, tail].filter(Boolean).join(" · ");
}

/** The line of a workspace's row (subject FIRST per INFORMATION.md Rule 12): what it needs, else what moves
 *  ("Fix bar flicker · 3 working"), else honest local-branch or 0-thread status. */
export function goalLine(g: Goal, threads: Record<string, Thread>): string {
  const needs = goalNeedsLine(g, threads);
  if (needs) return needs;
  if (!g.threads.length && !g.finishedAt) return "No threads yet";
  if (g.moving) {
    const move = g.threads.filter((id) => threads[id]?.attention.section === "working");
    const works = move.filter((id) => threads[id].attention.state !== "waiting");
    if (g.moving === 1 && move[0] === g.lead) return works.length ? "The lead is working" : threads[g.lead].attention.reason || "The lead waits";
    if (g.moving === 1) return (move.length === 1 && threads[move[0]].title) || "1 thread moving";
    const waiting = g.waiting ?? 0;
    const working = g.moving - waiting;
    const count = g.waiting === undefined ? `${g.moving} threads moving` : [working ? `${working} working` : "", waiting ? `${waiting} waiting` : ""].filter(Boolean).join(", ");
    const about = (works.length ? works : move).filter((id) => id !== g.lead).at(-1);
    return about ? `${threads[about].title || "Untitled"} · ${count}` : count;
  }
  if (!g.finishedAt) {
    const local = workspaceLocalBranches(g, threads);
    if (local > 0) return local === 1 ? "1 local branch" : `${local} local branches`;
  }
  return "";
}

/** Specific primary CTA for the workspace header strip (V0.workspace-ux). */
export type WorkspaceCTA =
  | { kind: "reopen" }
  | { kind: "close"; offer: boolean }
  | { kind: "round"; count: number }
  | { kind: "thread"; label: "Answer" | "Merge" | "Run" | "Approve" | "Open"; thread: Thread; tab?: string }
  | { kind: "check"; point: GoalPoint };

export function workspacePrimaryAction(g: Goal, threads: Record<string, Thread>): WorkspaceCTA | null {
  if (g.finishedAt) return { kind: "reopen" };
  const waitingThreads = g.threads.flatMap((id) => (threads[id]?.attention.section === "needs" ? [threads[id]] : []));
  const ask = goalAsk(g);
  // If ready to close and no non-settle thread waits (or offer covers settle offers), offer Close.
  const nonSettleWaits = waitingThreads.filter((t) => !(g.offer && t.attention.group === "settle"));
  const totalWaiting = nonSettleWaits.length + (ask && ask.kind === "check" ? 1 : 0);
  if (g.ready && totalWaiting === 0) return { kind: "close", offer: g.offer };
  if (totalWaiting >= 2) return { kind: "round", count: totalWaiting };
  if (nonSettleWaits.length === 1) {
    const first = nonSettleWaits[0];
    const d = currentDecision(first);
    if (d?.kind === "ask") return { kind: "thread", label: "Answer", thread: first };
    if (d?.kind === "effect" && d.effect?.action === "pr.merge") return { kind: "thread", label: "Merge", thread: first, tab: "changes" };
    if (d?.kind === "approval") return { kind: "thread", label: "Approve", thread: first };
    if (first.attention.word === "Run" || dockRun(first)) return { kind: "thread", label: "Run", thread: first };
    if (rowNeed(first)?.need.cause === "ready") return { kind: "thread", label: "Merge", thread: first, tab: "changes" };
    if (first.attention.group === "answer") return { kind: "thread", label: "Answer", thread: first };
    if (first.attention.group === "approve") return { kind: "thread", label: "Approve", thread: first };
    return { kind: "thread", label: "Open", thread: first };
  }
  if (ask?.kind === "check" && ask.point) return { kind: "check", point: ask.point };
  if (g.ready) return { kind: "close", offer: g.offer };
  return null;
}

/** The group of Your move a workspace's row sits in: the first that any of its threads is in. */
function goalGroup(g: Goal): NeedsCode {
  const n = g.needs;
  if (n.answer) return "answer";
  if (n.merge || n.run || n.allow || n.check) return "approve";
  return n.unblock ? "unblock" : "settle";
}

function goalAttention(g: Goal, threads: Record<string, Thread>): Attention {
  if (g.section === "needs") {
    const group = goalGroup(g);
    return { section: "needs", state: group === "answer" ? "asking" : "blocked", group, reason: goalNeedsLine(g, threads) };
  }
  if (!g.threads.length && !g.finishedAt) {
    return { section: "working", state: "waiting", reason: "No threads yet" };
  }
  if (g.section === "working") {
    const moves = g.threads.flatMap((id) => (threads[id]?.attention.section === "working" ? [threads[id].attention.state] : []));
    return { section: "working", state: moves.length && moves.every((s) => s === "waiting") ? "waiting" : "working", reason: goalLine(g, threads) };
  }
  const local = g.finishedAt ? 0 : workspaceLocalBranches(g, threads);
  const reason = local > 0 ? (local === 1 ? "1 local branch" : `${local} local branches`) : "";
  return { section: "seen", state: g.unread && !local ? "done" : "seen", reason };
}

/** A workspace's row is for the workspace alone: no thread command acts on it, from a key, a swipe or a bulk settle. */
const THREAD_ONLY = "This is a workspace. Open it to act on its threads.";
const NO_THREAD_COMMANDS = Object.fromEntries(
  ["settle", "settleWhenDone", "snooze", "archive", "pin", "markSeen", "markUnseen", "setProject", "send", "retry", "handover", "setModel", "interrupt"].map((k) => [`thread.${k}`, THREAD_ONLY]),
);

function standIn(g: Goal, attention: Attention): Thread {
  return {
    id: g.id,
    hostId: g.hostId,
    title: g.title,
    cwd: "",
    project: "",
    ...(g.projectId ? { projectId: g.projectId } : {}),
    profile: "",
    model: "",
    createdAt: g.createdAt,
    updatedAt: g.activityAt,
    activityAt: g.activityAt,
    running: false,
    attention,
    decisions: [],
    tasks: [],
    plan: [],
    changes: [],
    offers: [],
    runs: [],
    outbox: [],
    conduct: {},
    unavailable: NO_THREAD_COMMANDS,
    goal: g,
  };
}

const rowCache = new WeakMap<Goal, Thread>();

/** The workspace's fixed row, in the shape of a thread: the list keeps it still and walks it as it does a thread.
 *  The same object while the workspace and the line it shows are the same, so an unchanged row is not drawn again. */
export function goalRow(g: Goal, threads: Record<string, Thread>): Thread {
  const at = goalAttention(g, threads);
  const had = rowCache.get(g);
  if (had && had.attention.state === at.state && had.attention.reason === at.reason) return had;
  const t = standIn(g, at);
  rowCache.set(g, t);
  return t;
}

/** What only the owner can do for the workspace itself, not for one of its threads. */
export interface GoalAsk {
  kind: "finish" | "check";
  point?: GoalPoint;
}

export function goalAsk(g: Goal): GoalAsk | null {
  if (g.finishedAt) return null;
  if (g.offer) return { kind: "finish" };
  const point = g.points.find((p) => p.check && p.state === "yours");
  return point ? { kind: "check", point } : null;
}

const askCache = new WeakMap<Goal, Thread>();

/** The workspaces that ask something of their own, as rows for Your move, the round and the status screen: their threads' asks
 *  are there as the threads themselves. */
export function goalAskRows(goals: readonly Goal[]): Thread[] {
  return goals.flatMap((g) => {
    const had = askCache.get(g);
    if (had) return [had];
    const ask = goalAsk(g);
    if (!ask) return [];
    const at: Attention =
      ask.kind === "finish"
        ? { section: "needs", state: "blocked", group: "settle", word: "Close", subject: "Every point is done", reason: "Close: Every point is done" }
        : { section: "needs", state: "blocked", group: "approve", word: "Check", subject: ask.point!.text, reason: `Check: ${ask.point!.text}` };
    const t: Thread = { ...standIn(g, at), goalAsk: true };
    askCache.set(g, t);
    return [t];
  });
}

export interface FoldScope {
  /** Selected canonical/linked project id when filtering by project */
  project?: string | null;
  projects?: Project[];
  hostsOff?: readonly string[];
}

/** V0.workspace-section: the open workspaces the inbox shows, in their fixed order: the oldest first, so a new one goes last
 *  and nothing a thread does moves one. `visible` are the threads the filters and the quiet hours let through: a workspace
 *  shows when one of its threads does, when its `projects[]` matches the active project filter (Link-aware, decision 0034),
 *  or when Fyr holds none of its threads here and its host is on. */
export function goalsInView(visible: Record<string, Thread>, goals: readonly Goal[], all: Record<string, Thread>, scope?: FoldScope): Goal[] {
  const off = scope?.hostsOff?.length ? new Set(scope.hostsOff) : null;
  const seen = (g: Goal): boolean => {
    if (off?.has(g.hostId)) return false;
    const known = g.threads.filter((id) => all[id]);
    if (known.some((id) => visible[id])) return true;
    return scope?.project && scope.projects ? workspaceHasProject(g, scope.project, scope.projects) : !known.length;
  };
  const at = (g: Goal) => Date.parse(g.createdAt) || 0;
  return openGoals(goals)
    .filter(seen)
    .sort((a, b) => at(a) - at(b) || (a.id < b.id ? -1 : 1));
}

/** A search finds a workspace by the words of its title or of a point. */
export function goalMatches(g: Goal, q: string): boolean {
  const text = [g.title, ...g.points.map((p) => p.text)].join(" ").toLowerCase();
  return q.toLowerCase().split(/\s+/).every((w) => text.includes(w));
}

/** The words on a workspace's fixed row (V0.workspace-section): where the owner finds what waits, what stands still, and what
 *  moves, with one thread named while the group is folded. Its threads that wait are rows of Your move, not repeated here. */
export function groupLine(g: Goal, group: WorkspaceGroup, threads: Record<string, Thread>, open: boolean): string {
  const held = group.members.filter(onHold).length;
  const isStopped = (t: Thread) => t.attention.section === "seen" && t.attention.group === "stopped";
  const stopped = group.members.filter(isStopped).length;
  // the lead stands among the members also when it is finished or settled (V0.lead-row)
  const moves = group.members.filter((t) => !isStopped(t) && !onHold(t) && t.attention.section !== "seen" && t.attention.section !== "settled");
  const pinned = group.pinned.filter((t) => t.attention.section === "needs").length;
  const about = open ? undefined : (moves.filter((t) => t.id !== g.lead).at(-1)?.title ?? "");
  const parts = [
    group.yours ? `${group.yours} in Your move` : "",
    pinned ? `${pinned} pinned ${pinned === 1 ? "waits" : "wait"} for you` : "",
    stopped ? `${stopped} stopped` : "",
    held ? `${held} on hold` : "",
    moves.length ? `${moves.length} moving${about ? `: ${about}` : ""}` : "",
  ].filter(Boolean);
  if (parts.length) return parts.join(" · ");
  if (!g.threads.length) return "No threads yet";
  const local = workspaceLocalBranches(g, threads);
  if (local) return local === 1 ? "1 local branch" : `${local} local branches`;
  return restLine({ rest: [...group.members, ...group.rest] }); // only what is over: a finished lead stands among the members
}

/** The one line that stands for what is over or put away in a group: "3 finished, 1 unread · 1 snoozed · 12 settled". */
export function restLine(group: Pick<WorkspaceGroup, "rest">): string {
  const n = (f: (t: Thread) => boolean) => group.rest.filter(f).length;
  const snoozed = n((t) => t.attention.section === "snoozed");
  const settled = n((t) => t.attention.section === "settled");
  const finished = group.rest.length - snoozed - settled;
  const unread = n((t) => t.attention.section === "seen" && t.attention.state === "done");
  return [finished && `${finished} finished${unread ? `, ${unread} unread` : ""}`, snoozed && `${snoozed} snoozed`, settled && `${settled} settled`].filter(Boolean).join(" · ");
}

/** Where the group's other threads are, so that none is only missing: "1 waits in Your move · 2 hidden by the filters". */
export function elsewhereLine(group: Pick<WorkspaceGroup, "yours" | "pinned" | "lone">, hidden: { filter: number; quiet: number }): string {
  return [
    group.yours && `${group.yours} ${group.yours === 1 ? "waits" : "wait"} in Your move`,
    group.pinned.length && `${group.pinned.length} pinned at the top`,
    group.lone && `${group.lone} found by the search, below`,
    hidden.filter && `${hidden.filter} hidden by the filters`,
    hidden.quiet && `${hidden.quiet} in quiet hours`,
  ]
    .filter(Boolean)
    .join(" · ");
}

/** What Close workspace does to its threads: which settle, which run now and stop, which stay pinned,
 *  and which local unpushed branches / open PRs remain unmerged. */
export function finishPlan(g: Goal, threads: Record<string, Thread>): { settle: Thread[]; stops: Thread[]; kept: number; unpushed: Change[]; openPrs: Change[] } {
  const open = g.threads.flatMap((id) => (threads[id] && !threads[id].settledAt && !threads[id].archivedAt ? [threads[id]] : []));
  const settle = open.filter((t) => !t.pinnedAt);
  const changes = workspaceOpenChanges(g, threads);
  const unpushed = changes.filter((c) => c.phase === "working" && !c.pr);
  const openPrs = changes.filter((c) => c.pr?.state === "OPEN");
  return { settle, stops: settle.filter((t) => t.running || t.attention.section === "working"), kept: open.length - settle.length, unpushed, openPrs };
}

const threadsWord = (n: number) => (n === 1 ? "1 thread" : `${n} threads`);

/** The line under Close workspace: "Settles its 3 threads. You can undo it." */
export function finishText(p: { settle: readonly unknown[]; kept: number }): string {
  const n = p.settle.length;
  const what = n ? `Settles its ${threadsWord(n)}.` : "Its threads are settled already.";
  return [what, p.kept ? `${p.kept} pinned ${p.kept === 1 ? "stays" : "stay"}.` : "", "You can undo it."].filter(Boolean).join(" ");
}

/** A thread that has started this many others may be a workspace: Fyr offers it once, and the owner chooses. */
export const OFFER_AFTER = 3;

/** How many threads this one started, when that is enough to offer a workspace; 0: no offer. `No` ends it for the thread. */
export function goalOffer(t: Thread, threads: Record<string, Thread>, inGoal: ReadonlyMap<string, Goal>): number {
  if (t.goal || t.noGoalOffer || t.settledAt || t.archivedAt || inGoal.has(t.id)) return 0;
  let n = 0;
  for (const id in threads) if (threads[id].parent === t.id) n++;
  return n >= OFFER_AFTER ? n : 0;
}

/** The threads the owner may tick into a workspace `t` leads: those it started (and its starter and siblings) first, then the
 *  others of its project, newest first. One host only: a workspace lives on its host. None is ticked for them. */
export function goalCandidates(
  t: Pick<Thread, "id" | "hostId" | "parent" | "projectId">,
  threads: Record<string, Thread>,
  inGoal: ReadonlyMap<string, Goal>,
  extraProjects?: readonly string[],
): { related: Thread[]; project: Thread[]; other: Thread[] } {
  const related: Thread[] = [];
  const project: Thread[] = [];
  const other: Thread[] = [];
  const kin = new Set(t.id ? [t.id] : []);
  if (t.id) {
    for (let grew = true; grew; ) {
      grew = false;
      for (const x of Object.values(threads)) if (x.parent && kin.has(x.parent) && !kin.has(x.id)) grew = !!kin.add(x.id);
    }
  }
  const projSet = new Set([...(extraProjects ?? []), ...(t.projectId ? [t.projectId] : [])]);
  for (const x of Object.values(threads)) {
    const g = inGoal.get(x.id);
    if (x.id === t.id || x.hostId !== t.hostId || x.archivedAt || (g && !g.finishedAt)) continue;
    if (t.id && (kin.has(x.id) || x.id === t.parent || (!!t.parent && x.parent === t.parent))) related.push(x);
    else if (!x.settledAt && x.projectId && projSet.has(x.projectId)) project.push(x);
    else if (!x.settledAt && !t.id) other.push(x);
  }
  const at = (x: Thread) => Date.parse(x.activityAt ?? x.updatedAt) || 0;
  const newest = (a: Thread, b: Thread) => at(b) - at(a) || (a.id < b.id ? -1 : 1);
  return { related: related.sort(newest), project: project.sort(newest), other: other.sort(newest) };
}

/** Candidate threads for adding to an existing workspace (works for both lead and owner-led workspaces). */
export function workspaceCandidates(g: Goal, threads: Record<string, Thread>, inGoal: ReadonlyMap<string, Goal>): { related: Thread[]; project: Thread[]; other: Thread[] } {
  const lead = g.lead ? threads[g.lead] : undefined;
  const base = lead ?? { id: "", hostId: g.hostId, parent: undefined, projectId: g.projects[0] ?? g.projectId };
  return goalCandidates(base, threads, inGoal, g.projects);
}

/** The workspace's threads as its page lists them: those that wait for the owner, then what moves, then the rest, newest
 *  first; the lead before others alike. */
export function goalThreads(g: Goal, threads: Record<string, Thread>): Thread[] {
  const rank = (t: Thread) => (t.archivedAt ? 4 : t.attention.section === "needs" ? 0 : t.attention.section === "working" ? 1 : t.settledAt ? 3 : 2);
  const at = (t: Thread) => Date.parse(t.activityAt ?? t.updatedAt) || 0;
  return g.threads.flatMap((id) => (threads[id] ? [threads[id]] : [])).sort((a, b) => rank(a) - rank(b) || Number(b.id === g.lead) - Number(a.id === g.lead) || at(b) - at(a));
}

/** More finished things than this fold into one line on a workspace's page. */
export const FOLD_OVER = 2;

/** The done points to fold as the page opens: none in a workspace that is closed or all done, where they are the answer. */
export function donePointsToFold(g: Goal): string[] {
  const done = g.points.flatMap((p) => (p.state === "done" ? [p.id] : []));
  return !g.finishedAt && done.length > FOLD_OVER && done.length < g.points.length ? done : [];
}

/** Whose words the list is in, said once over it; "" when the owner has changed it or when there is no list. */
export function goalDraftLine(g: Goal): string {
  if (g.finishedAt || !g.points.length) return "";
  // Once work has landed the list is no draft any more.
  return g.points.every((p) => p.by !== "owner" && p.state !== "done" && !p.landed) ? "Written from your words. Change it whenever you like; the work does not wait for it." : "";
}

/** V0.goals-client: when this device last looked at each workspace's page (ms); the newest hundred are kept. */
export const GOAL_LOOK_KEY = "fyr.goalLook";
export function looksWith(had: Record<string, number>, id: string, at: number): Record<string, number> {
  const rest = Object.entries(had ?? {}).filter(([k, v]) => k !== id && typeof v === "number");
  return Object.fromEntries([[id, at] as const, ...rest.sort((a, b) => b[1] - a[1])].slice(0, 100));
}

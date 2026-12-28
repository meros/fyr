// V0.goals-client (decision 0050, SPEC 3.19 and 13.4): a goal as both fronts show it. Pure: the wire shape, the row that
// stands in for a goal's threads in the inbox, the words on it, what a round asks for a goal, and what its page lists.
// The host works out every state (internal/core/goalview.go); nothing here is an agent's claim or a model's text.

import { currentDecision } from "../../api/decode.ts";
import { needsGroupRank, rowDetail, rowState } from "../inbox/rows.ts";
import type { Attention, NeedsCode, Thread } from "../../state/types/thread.ts";
import type { Goal, GoalPoint } from "./goal-decode.ts";

export * from "./goal-decode.ts";

/** A goal's id, as a thread's is not: the two share the list, the routes and the open row. */
export const isGoalId = (id: string | null | undefined): boolean => !!id && /(^|\/)goal_[0-9a-z]+$/.test(id);

export const openGoals = (goals: readonly Goal[]): Goal[] => goals.filter((g) => !g.finishedAt);

/** The goal each thread is in: the open one, else the newest finished one. */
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

/** What a goal needs, in the owner's words: "1 choice, 1 to merge". */
export function goalNeedsText(g: Pick<Goal, "needs" | "offer">): string {
  if (g.offer) return "Ready to finish"; // what its threads still offer is to settle, which Finish does
  const n = g.needs;
  const to = (k: number, verb: string) => (k ? [`${k} to ${verb}`] : []);
  const parts = [...some(n.answer, "choice"), ...to(n.merge, "merge"), ...to(n.run, "run"), ...to(n.allow, "allow"), ...to(n.unblock, "unblock"), ...to(n.check, "check"), ...to(n.settle, "settle")];
  return parts.join(", ");
}

/** The thread of the goal that waits for the owner first. */
export function goalFirstNeed(g: Goal, threads: Record<string, Thread>): Thread | undefined {
  return g.threads.flatMap((id) => (threads[id]?.attention.section === "needs" ? [threads[id]] : [])).sort((a, b) => needsGroupRank(a) - needsGroupRank(b))[0];
}

/** V0.owner-words: a count never stands alone: the needs, then the subject of the first one ("1 choice: Which store?"),
 *  as its own row says it. */
function goalNeedsLine(g: Goal, threads: Record<string, Thread>): string {
  const text = goalNeedsText(g);
  if (!text || g.offer) return text;
  const first = goalFirstNeed(g, threads);
  const check = g.needs.check ? g.points.find((p) => p.check && p.state === "yours")?.text : undefined;
  // An approval's subject is a command line: its action says enough here ("Run command").
  const about = first ? (currentDecision(first)?.kind === "approval" ? rowState(first) : rowDetail(first)) || first.title : check;
  return about ? `${text}: ${about}` : text;
}

/** "4 of 6 done"; before its list, what it waits for. */
export function goalDoneText(g: Pick<Goal, "done" | "points">): string {
  return g.points.length ? `${g.done} of ${g.points.length} done` : "No list yet";
}

/** The line of a goal's row: what it needs, else what moves (one thread by its title; the lead as such, since its title is often the goal's own), else nothing.
 *  V0.goal-progress: several are counted by what they do, and the newest of them is named: "6 working, 11 waiting: Faster orders". */
export function goalLine(g: Goal, threads: Record<string, Thread>): string {
  const needs = goalNeedsLine(g, threads);
  if (needs) return needs;
  if (!g.threads.length && !g.finishedAt && g.section === "working") return "No threads yet";
  if (!g.moving) return "";
  const move = g.threads.filter((id) => threads[id]?.attention.section === "working");
  const works = move.filter((id) => threads[id].attention.state !== "waiting");
  if (g.moving === 1 && move[0] === g.lead) return works.length ? "The lead is working" : threads[g.lead].attention.reason || "The lead waits";
  if (g.moving === 1) return (move.length === 1 && threads[move[0]].title) || "1 thread moving";
  const waiting = g.waiting ?? 0;
  const working = g.moving - waiting;
  const count = g.waiting === undefined ? `${g.moving} threads moving` : [working ? `${working} working` : "", waiting ? `${waiting} waiting` : ""].filter(Boolean).join(", ");
  const about = (works.length ? works : move).filter((id) => id !== g.lead).at(-1);
  return about ? `${count}: ${threads[about].title || "Untitled"}` : count;
}

/** The group of Your move a goal's row sits in: the first that any of its threads is in. */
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
  if (g.section === "working") {
    if (!g.threads.length && !g.finishedAt) {
      return { section: "working", state: "waiting", reason: "No threads yet" };
    }
    const moves = g.threads.flatMap((id) => (threads[id]?.attention.section === "working" ? [threads[id].attention.state] : []));
    return { section: "working", state: moves.length && moves.every((s) => s === "waiting") ? "waiting" : "working", reason: goalLine(g, threads) };
  }
  return { section: "seen", state: g.unread ? "done" : "seen", reason: "" };
}

/** A goal's row is for the goal alone: no thread command acts on it, from a key, a swipe or a bulk settle. */
const THREAD_ONLY = "This is a goal. Open it to act on its threads.";
const NO_THREAD_COMMANDS = Object.fromEntries(
  ["settle", "settleWhenDone", "snooze", "archive", "pin", "markSeen", "markUnseen", "setProject", "send", "retry", "handover", "interrupt"].map((k) => [`thread.${k}`, THREAD_ONLY]),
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

/** The goal's one row, in the shape of a thread: the list sorts, keeps still, walks and counts it as it does a thread.
 *  The same object while the goal and the line it shows are the same, so an unchanged row is not drawn again. */
export function goalRow(g: Goal, threads: Record<string, Thread>): Thread {
  const at = goalAttention(g, threads);
  const had = rowCache.get(g);
  if (had && had.attention.state === at.state && had.attention.reason === at.reason) return had;
  const t = standIn(g, at);
  rowCache.set(g, t);
  return t;
}

/** What only the owner can do for the goal itself, not for one of its threads. */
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

/** The goals that ask something of their own, as rows for the round and the status screen: their threads' asks are there
 *  as the threads themselves. */
export function goalAskRows(goals: readonly Goal[]): Thread[] {
  return goals.flatMap((g) => {
    const had = askCache.get(g);
    if (had) return [had];
    const ask = goalAsk(g);
    if (!ask) return [];
    const at: Attention =
      ask.kind === "finish"
        ? { section: "needs", state: "blocked", group: "settle", word: "Finish", subject: "Every point is done", reason: "Finish: Every point is done" }
        : { section: "needs", state: "blocked", group: "approve", word: "Check", subject: ask.point!.text, reason: `Check: ${ask.point!.text}` };
    const t = standIn(g, at);
    askCache.set(g, t);
    return [t];
  });
}

/** The inbox of Goals: each goal's row in place of its threads. `visible` are the threads the filters and the quiet
 *  hours let through: a goal shows when one of its threads does, or when Fyr holds none of them here. */
export function foldGoals(visible: Record<string, Thread>, goals: readonly Goal[], all: Record<string, Thread>, row = (g: Goal) => goalRow(g, all)): Record<string, Thread> {
  const open = openGoals(goals);
  if (!open.length) return visible;
  const out = { ...visible };
  for (const g of open) {
    const known = g.threads.filter((id) => all[id]);
    if (known.length && !known.some((id) => visible[id])) continue;
    for (const id of known) delete out[id];
    out[g.id] = row(g) ?? goalRow(g, all);
  }
  return out;
}

const hasWords = (text: string, q: string) => q.toLowerCase().split(/\s+/).every((w) => text.toLowerCase().includes(w));

/** A search in Goals: the goal's row when its title or a point has the words, in place of its threads; else the threads
 *  that match, each on its own row. `matches` are the threads the search found, `visible` all it could find. */
export function searchGoals(matches: Record<string, Thread>, goals: readonly Goal[], visible: Record<string, Thread>, all: Record<string, Thread>, q: string, row?: (g: Goal) => Thread): Record<string, Thread> {
  const hit = openGoals(goals).filter((g) => hasWords([g.title, ...g.points.map((p) => p.text)].join(" "), q));
  if (!hit.length) return matches;
  const rows = foldGoals(visible, hit, all, row);
  const out = { ...matches };
  for (const g of hit) {
    if (!rows[g.id]) continue;
    for (const id of g.threads) delete out[id];
    out[g.id] = rows[g.id];
  }
  return out;
}

/** What Finish does to the goal's threads: which settle, and which of them run now and stop. A pinned one stays. */
export function finishPlan(g: Goal, threads: Record<string, Thread>): { settle: Thread[]; stops: Thread[]; kept: number } {
  const open = g.threads.flatMap((id) => (threads[id] && !threads[id].settledAt && !threads[id].archivedAt ? [threads[id]] : []));
  const settle = open.filter((t) => !t.pinnedAt);
  return { settle, stops: settle.filter((t) => t.running || t.attention.section === "working"), kept: open.length - settle.length };
}

const threadsWord = (n: number) => (n === 1 ? "1 thread" : `${n} threads`);

/** The line under Finish: "Settles its 3 threads. You can undo it." */
export function finishText(p: { settle: readonly unknown[]; kept: number }): string {
  const n = p.settle.length;
  const what = n ? `Settles its ${threadsWord(n)}.` : "Its threads are settled already.";
  return [what, p.kept ? `${p.kept} pinned ${p.kept === 1 ? "stays" : "stay"}.` : "", "You can undo it."].filter(Boolean).join(" ");
}

/** A thread that has started this many others may be a goal: Fyr offers it once, and the owner chooses. */
export const OFFER_AFTER = 3;

/** How many threads this one started, when that is enough to offer a goal; 0: no offer. `No` ends it for the thread. */
export function goalOffer(t: Thread, threads: Record<string, Thread>, inGoal: ReadonlyMap<string, Goal>): number {
  if (t.goal || t.noGoalOffer || t.settledAt || t.archivedAt || inGoal.has(t.id)) return 0;
  let n = 0;
  for (const id in threads) if (threads[id].parent === t.id) n++;
  return n >= OFFER_AFTER ? n : 0;
}

/** The threads the owner may tick into a goal `t` leads: those it started (and its starter and siblings) first, then the
 *  others of its project, newest first. One host only: a goal lives on its lead's host. None is ticked for them. */
export function goalCandidates(t: Pick<Thread, "id" | "hostId" | "parent" | "projectId">, threads: Record<string, Thread>, inGoal: ReadonlyMap<string, Goal>): { related: Thread[]; project: Thread[] } {
  const related: Thread[] = [];
  const project: Thread[] = [];
  const kin = new Set([t.id]);
  for (let grew = true; grew; ) {
    grew = false;
    for (const x of Object.values(threads)) if (x.parent && kin.has(x.parent) && !kin.has(x.id)) grew = !!kin.add(x.id);
  }
  for (const x of Object.values(threads)) {
    const g = inGoal.get(x.id);
    if (x.id === t.id || x.hostId !== t.hostId || x.archivedAt || (g && !g.finishedAt)) continue;
    if (kin.has(x.id) || x.id === t.parent || (!!t.parent && x.parent === t.parent)) related.push(x);
    else if (!x.settledAt && !!t.projectId && x.projectId === t.projectId) project.push(x);
  }
  const at = (x: Thread) => Date.parse(x.activityAt ?? x.updatedAt) || 0;
  const newest = (a: Thread, b: Thread) => at(b) - at(a) || (a.id < b.id ? -1 : 1);
  return { related: related.sort(newest), project: project.sort(newest) };
}

/** The goal's threads as its page lists them: those that wait for the owner, then what moves, then the rest, newest
 *  first; the lead before others alike. */
export function goalThreads(g: Goal, threads: Record<string, Thread>): Thread[] {
  const rank = (t: Thread) => (t.archivedAt ? 4 : t.attention.section === "needs" ? 0 : t.attention.section === "working" ? 1 : t.settledAt ? 3 : 2);
  const at = (t: Thread) => Date.parse(t.activityAt ?? t.updatedAt) || 0;
  return g.threads.flatMap((id) => (threads[id] ? [threads[id]] : [])).sort((a, b) => rank(a) - rank(b) || Number(b.id === g.lead) - Number(a.id === g.lead) || at(b) - at(a));
}

/** More finished things than this fold into one line on a goal's page. */
export const FOLD_OVER = 2;

/** The done points to fold as the page opens: none in a goal that is finished or all done, where they are the answer. */
export function donePointsToFold(g: Goal): string[] {
  const done = g.points.flatMap((p) => (p.state === "done" ? [p.id] : []));
  return !g.finishedAt && done.length > FOLD_OVER && done.length < g.points.length ? done : [];
}

/** Whose words the list is in, said once over it; "" when the owner has changed it. */
export function goalDraftLine(g: Goal): string {
  if (g.finishedAt) return "";
  if (!g.points.length) return "The lead thread writes this list from your words. You can start it yourself.";
  // Once work has landed the list is no draft any more.
  return g.points.every((p) => p.by !== "owner" && p.state !== "done" && !p.landed) ? "Written from your words. Change it whenever you like; the work does not wait for it." : "";
}

/** V0.goals-client: which inbox this device shows once there is a goal: Goals, or All threads (today's, unchanged). */
export const INBOX_VIEW_KEY = "fyr.inboxView";
export type InboxView = "goals" | "threads";
export const decodeInboxView = (v: string | null): InboxView => (v === "threads" ? "threads" : "goals");

/** V0.goals-client: when this device last looked at each goal's page (ms); the newest hundred are kept. */
export const GOAL_LOOK_KEY = "fyr.goalLook";
export function looksWith(had: Record<string, number>, id: string, at: number): Record<string, number> {
  const rest = Object.entries(had ?? {}).filter(([k, v]) => k !== id && typeof v === "number");
  return Object.fromEntries([[id, at] as const, ...rest.sort((a, b) => b[1] - a[1])].slice(0, 100));
}

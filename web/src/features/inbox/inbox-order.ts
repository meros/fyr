// The inbox's sections and order, one rule for both fronts: which section a thread is in, how each section sorts, the
// flat j/k order, search, and which threads a bulk settle takes. Pure: no I/O, no clock reads.
import { compareHold } from "../snooze-quiet/hold.ts";
import { needsGroup, needsGroupRank } from "./rows.ts";
import type { QueueEntry } from "./slot-queue.ts";
import { isAvailable, ts } from "../../state/store.ts";
import type { AttentionState, Thread } from "../../state/types/thread.ts";

export type SectionKey = "needs" | "workspaces" | "stopped" | "seen" | "working" | "snoozed" | "settled";

/** V0.your-move, V0.ux-inbox-vocabulary-queue: linear sections whose visual order matches g1–g6.
 *  V0.hold-and-stopped: Stopped holds the threads that ended with nothing Fyr can see them wait for and no word from the
 *  agent of what it delivered; Finished only those whose agent reported a delivery. Finished merges unread and seen (unread sorted first with bold title + unread dot, then seen); Moving without you
 *  holds running, waiting and queued threads (V0.queue-in-moving). */
export const SECTIONS: { key: SectionKey; label: string; short: string; state: AttentionState | "stopped" | "workspaces"; g: string }[] = [
  { key: "needs", label: "Your move", short: "Yours", state: "asking", g: "1" },
  // V0.workspace-section: drawn only while there is an open workspace; `gw`, so that g1–g6 stay where the fingers know them.
  { key: "workspaces", label: "Workspaces", short: "Spaces", state: "workspaces", g: "w" },
  { key: "stopped", label: "Stopped", short: "Stopped", state: "stopped", g: "2" },
  { key: "seen", label: "Finished", short: "Finished", state: "seen", g: "3" },
  { key: "working", label: "Moving without you", short: "Moving", state: "working", g: "4" },
  { key: "snoozed", label: "Snoozed", short: "Snoozed", state: "snoozed", g: "5" },
  { key: "settled", label: "Settled", short: "Settled", state: "settled", g: "6" },
];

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
export type Sections = Record<SectionKey, Thread[]> & { pinned: Thread[]; /** V0.workspace-section: what is behind each row of `workspaces`, by its id */ groups: Readonly<Record<string, WorkspaceGroup>> };

/** V0.workspace-section: an open workspace's threads by where the list draws them, each in one place. The order is the one
 *  they joined the workspace in, so no thread's news moves a row. */
export interface WorkspaceGroup {
  /** rows of the group: what moves, is on hold or stopped */
  members: Thread[];
  /** behind the group's last line: finished, snoozed and settled */
  rest: Thread[];
  /** in the Pinned block */
  pinned: Thread[];
  /** how many cards of Your move are the workspace's: its threads', and its own */
  yours: number;
  /** found by the search by their own words, so drawn as rows of their own sections */
  lone: number;
}

/** What `sections` cannot read from the threads themselves about the workspaces' members. */
export interface Grouping {
  /** the search found these by their own words: they are not put behind a fold */
  lone?: ReadonlySet<string>;
  /** their settle offer is answered by their workspace's Close (round.ts `finishCovers`): no row of their own in Your move */
  covered?: ReadonlySet<string>;
}

/** The key of a group's last line among the unfolded ones: the finished threads unfold apart from the group. */
export const restKey = (goalId: string): string => `${goalId}#rest`;

/** The group that holds a thread as a row, and whether it is behind the group's last line. */
export function groupOf(sec: Pick<Sections, "groups">, id: string | null): { goal: string; rest: boolean; thread: Thread } | null {
  if (!id) return null;
  for (const goal in sec.groups) {
    const g = sec.groups[goal];
    const member = g.members.find((t) => t.id === id);
    const thread = member ?? g.rest.find((t) => t.id === id);
    if (thread) return { goal, rest: !member, thread };
  }
  return null;
}

/** V0.calm-5x: only Your move and open Workspaces start unfolded; Finished peeks its unread threads above the fold
 *  and folds already-seen ones, while Stopped, Moving without you, Snoozed and Settled start as quiet one-line headers. */
export const COLLAPSED_BY_DEFAULT: SectionKey[] = ["stopped", "seen", "working", "snoozed", "settled"];

/** Whether a section is unfolded: the owner's choice, else open unless collapsed by default. */
export function isOpen(k: SectionKey, open: Partial<Record<SectionKey, boolean>>): boolean {
  return open[k] ?? !COLLAPSED_BY_DEFAULT.includes(k);
}

/** V0.calm-5x: an unread Finished row peeks above the fold while Finished has not been explicitly folded or opened. */
export function isUnreadPeek(t: Thread, open: Partial<Record<SectionKey, boolean>>): boolean {
  return open.seen === undefined && isUnread(t);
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

/** V0.ux-inbox-vocabulary-queue: the linear sections match the host's section keys; Finished ("seen") holds both unread
 *  (`state: "done"`) and seen (`state: "seen"`) threads, with unread sorted first. V0.hold-and-stopped: the host sends a
 *  stopped thread in section "seen" with the group "stopped", so an older client still shows it. */
export function sectionOf(t: Thread): SectionKey | null {
  if (t.goal) return t.goalAsk ? "needs" : "workspaces";
  switch (t.attention?.section) {
    case "seen":
      return t.attention.group === "stopped" ? "stopped" : "seen";
    case "needs":
    case "working":
    case "snoozed":
    case "settled":
      return t.attention.section;
    default:
      return null; // archived or unknown: hidden
  }
}

/** The row's own key in the list: a workspace that asks has two rows, its fixed one and its ask in Your move. */
export const rowKey = (t: Thread): string => (t.goalAsk ? `ask:${t.id}` : t.id);

/** The section a row is drawn in, for the list's motion: a workspace's fixed row never leaves its own. */
export const rowSection = (t: Thread): string => (t.goal && !t.goalAsk ? "workspaces" : t.attention.section);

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
export function sections(threads: Record<string, Thread>, queue: readonly QueueEntry[] = [], arrivals: Readonly<Record<string, Arrival>> = {}, grouping: Grouping = {}): Sections {
  const groups: Record<string, WorkspaceGroup> = {};
  const out: Sections = { needs: [], workspaces: [], stopped: [], seen: [], working: [], snoozed: [], settled: [], pinned: [], groups };
  // V0.workspace-section: a workspace's row takes its threads out of the sections, but for those that wait for the owner,
  // the pinned ones and those a search found.
  const home = new Map<string, WorkspaceGroup>();
  const place = new Map<string, number>();
  const leads = new Set<string>();
  for (const id in threads) {
    const t = threads[id];
    if (!t.goal || t.goalAsk) continue;
    const g = (groups[t.id] = { members: [], rest: [], pinned: [], yours: 0, lone: 0 });
    if (t.goal.lead) leads.add(t.goal.lead);
    for (const x of t.goal.threads) if (!home.has(x)) home.set(x, g), place.set(x, place.size);
  }
  const queued = queue.length ? queuedIds(queue) : null;
  for (const id in threads) {
    const t = threads[id];
    const k = sectionOf(t);
    if (!k) continue;
    const at = k !== "needs" && k !== "workspaces" && queued?.has(t.id) ? "working" : k;
    const g = t.goal ? undefined : home.get(t.id);
    if (g && !isPinned(t)) {
      const covered = at === "needs" && !!grouping.covered?.has(t.id);
      if (at === "needs" && !covered) g.yours++;
      else if (!covered && grouping.lone?.has(t.id)) g.lone++;
      else {
        // V0.lead-row: the lead stands first in its group as long as the workspace is open, so the owner always finds it there;
        // one they snoozed is put away like any other.
        (at === "working" || at === "stopped" || (leads.has(t.id) && at !== "snoozed") ? g.members : g.rest).push(t);
        continue;
      }
    } else if (g) g.pinned.push(t);
    if (t.goalAsk && groups[t.id]) groups[t.id].yours++;
    out[at].push(t);
  }
  const joined = (a: Thread, b: Thread) => Number(leads.has(b.id)) - Number(leads.has(a.id)) || place.get(a.id)! - place.get(b.id)!;
  for (const id in groups) groups[id].members.sort(joined), groups[id].rest.sort(joined);
  const born = (t: Thread) => ts(t.createdAt);
  if (out.workspaces.length > 1) out.workspaces.sort((a, b) => born(a) - born(b) || compareId(a.id, b.id));
  const byArrival = compareArrival(arrivals);
  if (out.needs.length > 1) out.needs.sort(compareNeeds(arrivals));
  const unreadFirst = (a: Thread, b: Thread): number => {
    const ua = isUnread(a);
    const ub = isUnread(b);
    if (ua !== ub) return ua ? -1 : 1;
    return ua ? byArrival(a, b) : compareSeen(a, b);
  };
  if (out.stopped.length > 1) out.stopped.sort(unreadFirst);
  if (out.seen.length > 1) out.seen.sort(unreadFirst);
  // V0.hold-and-stopped: what is on hold goes last in Moving, each holder's threads together.
  if (out.working.length > 1) out.working.sort((a, b) => compareHold(a, b) || byArrival(a, b));
  if (out.snoozed.length > 1) out.snoozed.sort(compareWake);
  if (out.settled.length > 1) out.settled.sort(compareActivityDesc);
  for (let i = 0; i < SECTIONS.length; i++) {
    const list = out[SECTIONS[i].key];
    for (let j = 0; j < list.length; j++) if (isPinned(list[j])) out.pinned.push(list[j]);
  }
  return out;
}

/** Flat order used by j/k: the pinned threads, then the fixed section order. A limit counts a section's unpinned rows.
 *  V0.workspace-section: under a workspace's row its threads, when `unfolded` has it (left out: all of them). A workspace that
 *  asks something of its own is in it once, at its row in Your move. */
export function flatOrder(sec: Sections, limits?: Partial<Record<SectionKey, number>>, unfolded?: ReadonlySet<string>): string[] {
  const ids: string[] = [];
  const asks = new Set((limits?.needs ?? Infinity) > 0 ? sec.needs.filter((t) => t.goalAsk).map((t) => t.id) : []);
  for (let i = 0; i < sec.pinned.length; i++) ids.push(sec.pinned[i].id);
  for (let i = 0; i < SECTIONS.length; i++) {
    const key = SECTIONS[i].key;
    const list = sec[key];
    const lim = limits?.[key] ?? Infinity;
    if (lim <= 0) continue;
    let added = 0;
    for (let j = 0; j < list.length && added < lim; j++) {
      const t = list[j];
      if (isPinned(t)) continue;
      added++;
      if (key !== "workspaces") {
        ids.push(t.id);
        continue;
      }
      if (!asks.has(t.id)) ids.push(t.id);
      if (unfolded && !unfolded.has(t.id)) continue;
      const g = sec.groups[t.id];
      for (const x of g?.members ?? []) ids.push(x.id);
      if (!unfolded || unfolded.has(restKey(t.id))) for (const x of g?.rest ?? []) ids.push(x.id);
    }
  }
  return ids;
}

/** Search: every word of the query (any case, any order; V0.ai-search) in the title, the project or `#<PR number>`. */
export function matchesQuery(t: Thread, q: string): boolean {
  const text = `${t.title} ${t.project} ${t.pr ? "#" + t.pr.number : ""}`.toLowerCase();
  return q.toLowerCase().split(/\s+/).every((w) => text.includes(w));
}

/** V0.162, V0.settle-subgroup: a bulk settle (⇧E, Settle all, the phone's Settle N) takes the threads that can settle
 *  and leaves the pinned ones out: no settle, no unpin. `kept` counts the pinned threads it left. V0.189: a `sweep` (⇧E
 *  on a section) also leaves Unread out, what the owner has not read is not swept away (`unread` counts them); threads
 *  the owner picked one by one are their explicit choice and settle even when unread. V0.hold-and-stopped: a thread on
 *  hold is left out of every bulk settle (`held`), as the host leaves it; a sweep leaves out Stopped too (`stopped`). */
export interface BulkSettle {
  ids: string[];
  kept: number;
  unread: number;
  running: number;
  held: number;
  stopped: number;
}

export function bulkSettle(threads: Thread[], sweep = false): BulkSettle {
  const ids: string[] = [];
  let held = 0;
  let stopped = 0;
  let kept = 0;
  let unread = 0;
  let running = 0; // V0.203: only a thread's own Settle stops its run
  for (const t of threads) {
    if (isPinned(t)) kept++;
    else if (t.hold) held++;
    else if (t.running) running++;
    else if (sweep && sectionOf(t) === "stopped") stopped++;
    else if (sweep && isUnread(t)) unread++;
    else if (isAvailable(t, "thread.settle")) ids.push(t.id);
  }
  return { ids, kept, unread, running, held, stopped };
}

/** V0.189: the phone's Select all is a sweep: it picks every row but the unread ones (a pinned one stays picked, the
 *  settle counts it as pinned), so "Settle N" counts what it will settle and a row tapped afterwards is the owner's pick.
 *  V0.203: a running row is left out too, a bulk settle does not take it. V0.hold-and-stopped: nor does it pick what is on
 *  hold or stopped. */
export function selectAllIds(threads: Thread[]): string[] {
  return threads.filter((t) => !t.goal && (isPinned(t) || (!t.running && !t.hold && !isUnread(t) && sectionOf(t) !== "stopped"))).map((t) => t.id);
}

/** V0.189: the unread threads a Select all left out and the owner has not picked since, for the toast. */
export function sweptUnread(threads: Thread[], picked: ReadonlySet<string>): number {
  return threads.filter((t) => !t.goal && !isPinned(t) && sectionOf(t) === "seen" && isUnread(t) && !picked.has(t.id)).length;
}

/** The toast after a bulk settle: "Settled 7 threads; 1 pinned thread kept". */
export function bulkSettleText(settled: number, kept: number, unread = 0, running = 0, held = 0, stopped = 0): string {
  const head = settled === 0 ? "Nothing settled" : settled === 1 ? "Settled" : `Settled ${settled} threads`;
  const names = [kept && `${kept} pinned`, unread && `${unread} unread`, stopped && `${stopped} stopped`].filter(Boolean);
  const left = names.length > 2 ? `${names.slice(0, -1).join(", ")} and ${names.at(-1)}` : names.join(" and ");
  const parts = [head, left && `${left} ${kept + unread + stopped === 1 ? "thread" : "threads"} kept`, held && `${held} on hold`, running && `${running} still running`];
  return parts.filter(Boolean).join("; ");
}

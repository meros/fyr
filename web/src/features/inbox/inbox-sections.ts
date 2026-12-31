// Pure section-state calculations shared by the desktop inbox and the phone inbox (<InboxSections>).

import { snoozedHint } from "../snooze-quiet/snooze.ts";
import { drawnRows, type Guest } from "./selection.ts";
import type { Goal } from "../goals/goals.ts";
import { needsHeads } from "./rows.ts";
import { holdHeads, onHold, type HoldHead } from "../snooze-quiet/hold.ts";
import { canReorder, queuedRows, type QueueEntry } from "./slot-queue.ts";
import { finishedToSettle, isOpen, isUnread, restKey, SECTIONS, settleGroupToSettle, unpinned, type SectionKey, type Sections, type WorkspaceGroup } from "./inbox-order.ts";
import { isAvailable } from "../../state/store.ts";
import { isQuiet } from "../snooze-quiet/quiet.ts";
import type { Thread } from "../../state/types/thread.ts";

export const SECTION_LIMIT: Record<SectionKey, number> = { needs: 500, workspaces: 500, stopped: 400, seen: 400, working: 500, snoozed: 200, settled: 60 };

/** Section header hint shared by both fronts. */
export function inboxSectionHint(k: SectionKey, list: Thread[], now: number): string {
  if (k === "working") {
    const held = list.filter(onHold).length;
    const waiting = list.filter((t) => t.attention.state === "waiting").length - held;
    return [waiting && `${waiting} waiting`, held && `${held} on hold`].filter(Boolean).join(", ");
  }
  if (k === "snoozed") return snoozedHint(list, now);
  return "";
}

export interface SectionViewInput {
  key: SectionKey;
  sec: Sections;
  rows: Sections;
  open: Partial<Record<SectionKey, boolean>>;
  expanded: Partial<Record<SectionKey, boolean>>;
  guest: Guest | null;
  queue: QueueEntry[];
  ordering: boolean;
  selecting?: boolean;
  now: number;
  phone: boolean;
}

export interface SectionView {
  /** unpinned threads that count toward the header */
  list: Thread[];
  /** unpinned rows in the section (before limit/collapse) */
  rows: Thread[];
  /** section is expanded and non-empty */
  open: boolean;
  /** queued threads in Moving */
  inQueue: Thread[];
  /** reorder mode is active for this section */
  ord: boolean;
  /** the Reorder queue / Done button shows on the header */
  reorder: boolean;
  /** rows rendered under the header (excluding inQueue while ord is true) */
  shown: Thread[];
  /** header hint text */
  hint: string;
  /** Your move -> Settle sub-group settle-all ids */
  settleOffers: { ids: string[]; any: boolean };
  /** Finished section settle-all sweep ids (excludes unread and pinned on sweep) */
  finishedSettle: { ids: string[]; any: boolean };
  /** Your move sub-group headings by first thread id */
  heads: Record<string, string>;
  /** V0.hold-and-stopped: Moving's line above each holder's threads, by first thread id */
  holds: Record<string, HoldHead>;
  /** true when "Show all N" should render */
  hasMore: boolean;
  /** V0.calm-5x: Finished is peeking its unread rows above the fold (not explicitly opened or folded yet) */
  peekingUnread: boolean;
  /** V0.calm-5x: number of already-seen rows hidden behind the unread peek */
  hiddenSeen: number;
}

/** Computes all derived section state for one inbox section on desktop or phone. */
export function inboxSectionView(i: SectionViewInput): SectionView {
  const list = unpinned(i.sec[i.key]);
  const rows = unpinned(i.rows[i.key]); // V0.192: `list` counts, `rows` draws
  // V0.workspace-section: the owner orders the queue from Moving, also the places of threads that are rows of a workspace.
  const inGroups = i.key === "working" ? Object.values(i.rows.groups).flatMap((g) => [...g.members, ...g.rest]) : [];
  const waiting = i.key === "working" ? [...i.rows.working, ...inGroups] : [];
  const reorderable = canReorder(i.queue, waiting);
  // With every queued thread in a group Moving has no row to unfold; its header still holds the button.
  const open = rows.length > 0 ? isOpen(i.key, i.open) : reorderable;
  const limit = i.expanded[i.key] ? rows.length : SECTION_LIMIT[i.key];
  // V0.queue-in-moving: the queued threads keep their places in Moving; while the owner orders the queue they are
  // drawn in its order (QueueOrder) above the section's other rows.
  const inQueue = queuedRows(i.queue, waiting);
  const ord = i.ordering && open && inQueue.length > 0;
  const reorder = i.key === "working" && open && !i.selecting && (ord || reorderable);
  const shownBase = drawnRows(ord ? rows.filter((t) => !inQueue.includes(t)) : rows, open, limit, i.guest);
  const peekUnread = i.key === "seen" && !open && i.open.seen === undefined && rows.some(isUnread);
  const shown = peekUnread ? rows.filter((t, idx) => (isUnread(t) && idx < limit) || t.id === i.guest?.id) : shownBase;
  const hiddenSeen = peekUnread ? Math.max(0, rows.length - shown.length) : 0;
  const hint = inboxSectionHint(i.key, list, i.now);
  const settleOffers = i.key === "needs" ? settleGroupToSettle(i.sec.needs) : { ids: [], any: false };
  const finishedSettle = i.key === "seen" ? finishedToSettle(i.sec.seen) : { ids: [], any: false };
  const heads = i.key === "needs" ? needsHeads(shown) : {};
  const holds = i.key === "working" ? holdHeads(shown, rows) : {};
  const hasMore = open && rows.length > shown.length + (ord ? inQueue.filter((t) => rows.includes(t)).length : 0);
  return { list, rows, open, inQueue, ord, reorder, shown, hint, settleOffers, finishedSettle, heads, holds, hasMore, peekingUnread: peekUnread, hiddenSeen };
}

export interface GroupView {
  open: boolean;
  /** the finished line is unfolded too */
  restOpen: boolean;
  /** there is something to unfold */
  any: boolean;
  members: Thread[];
  rest: Thread[];
  /** on hold in this group: how many, and those Resume all takes */
  held: { n: number; ids: string[] };
  /** threads of the workspace the list has nowhere, and what hides them */
  hidden: { filter: number; quiet: number };
}

/** V0.workspace-section: what a workspace's group draws, on both fronts. `ordering` are the threads that Moving draws in the
 *  queue's order meanwhile. The current thread shows alone while a fold hides it (V0.192). */
export function groupView(g: Goal, group: WorkspaceGroup, o: { unfolded: ReadonlySet<string>; guest: Guest | null; threads: Record<string, Thread>; drawn: ReadonlySet<string>; now: number; ordering?: readonly Thread[] }): GroupView {
  const open = o.unfolded.has(g.id);
  const restOpen = open && o.unfolded.has(restKey(g.id));
  const here = (list: Thread[], shown: boolean) => list.filter((t) => !o.ordering?.includes(t) && (shown || t.id === o.guest?.id));
  const held = group.members.filter(onHold);
  const hidden = { filter: 0, quiet: 0 };
  for (const id of g.threads) {
    const t = o.threads[id];
    if (!t || o.drawn.has(id) || t.archivedAt || t.shelvedAt) continue;
    if (isQuiet(t, o.now)) hidden.quiet++;
    else hidden.filter++;
  }
  return {
    open,
    restOpen,
    any: g.threads.some((id) => o.threads[id] && !o.threads[id].archivedAt),
    members: here(group.members, open),
    rest: here(group.rest, restOpen),
    held: { n: held.length, ids: held.filter((t) => isAvailable(t, "thread.resume")).map((t) => t.id) },
    hidden,
  };
}

/** Every thread `rows` holds, folded away or not. */
export function heldIds(rows: Sections): Set<string> {
  const out = new Set<string>();
  for (const s of SECTIONS) for (const t of rows[s.key]) out.add(t.id);
  for (const g of Object.values(rows.groups)) for (const t of [...g.members, ...g.rest]) out.add(t.id);
  return out;
}

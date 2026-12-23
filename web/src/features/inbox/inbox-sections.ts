// Pure section-state calculations shared by the desktop inbox and the phone inbox (<InboxSections>).

import { snoozedHint } from "../snooze-quiet/snooze.ts";
import { drawnRows, type Guest } from "./selection.ts";
import { needsHeads } from "./rows.ts";
import { holdHeads, onHold, type HoldHead } from "../snooze-quiet/hold.ts";
import { canReorder, queuedRows, type QueueEntry } from "./slot-queue.ts";
import { finishedToSettle, isOpen, settleGroupToSettle, unpinned, type SectionKey, type Sections } from "./inbox-order.ts";
import type { Thread } from "../../state/types/thread.ts";

export const SECTION_LIMIT: Record<SectionKey, number> = { needs: 500, stopped: 400, seen: 400, working: 500, snoozed: 200, settled: 60 };

/** Section header hint shared by both fronts. */
export function inboxSectionHint(k: SectionKey, list: Thread[], now: number): string {
  if (k === "working") {
    const held = list.filter(onHold).length;
    const waiting = list.filter((t) => t.attention.state === "waiting").length - held;
    return [waiting && `${waiting} waiting`, held && `${held} on hold`].filter(Boolean).join(", ");
  }
  if (k === "snoozed") return snoozedHint(list, now);
  if (k === "settled") return "last 24 h";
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
}

/** Computes all derived section state for one inbox section on desktop or phone. */
export function inboxSectionView(i: SectionViewInput): SectionView {
  const list = unpinned(i.sec[i.key]);
  const rows = unpinned(i.rows[i.key]); // V0.192: `list` counts, `rows` draws
  const open = isOpen(i.key, i.open) && rows.length > 0;
  const limit = i.expanded[i.key] ? rows.length : SECTION_LIMIT[i.key];
  // V0.queue-in-moving: the queued threads keep their places in Moving; while the owner orders the queue they are
  // drawn in its order (QueueOrder) above the section's other rows.
  const inQueue = i.key === "working" ? queuedRows(i.queue, i.rows.working) : [];
  const ord = i.ordering && open && inQueue.length > 0;
  const reorder = i.key === "working" && open && !i.selecting && (ord || canReorder(i.queue, i.rows.working));
  const shown = drawnRows(ord ? rows.filter((t) => !inQueue.includes(t)) : rows, open, limit, i.guest);
  const hint = inboxSectionHint(i.key, list, i.now);
  const settleOffers = i.key === "needs" ? settleGroupToSettle(i.sec.needs) : { ids: [], any: false };
  const finishedSettle = i.key === "seen" ? finishedToSettle(i.sec.seen) : { ids: [], any: false };
  const heads = i.key === "needs" ? needsHeads(shown) : {};
  const holds = i.key === "working" ? holdHeads(shown, rows) : {};
  const hasMore = open && rows.length > shown.length + (ord ? inQueue.length : 0);
  return { list, rows, open, inQueue, ord, reorder, shown, hint, settleOffers, finishedSettle, heads, holds, hasMore };
}

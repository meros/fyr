// Pure section-state calculations shared by the desktop inbox and the phone inbox (<InboxSections>).

import { snoozedHint } from "./snooze.ts";
import { drawnRows, type Guest } from "./selection.ts";
import { needsHeads } from "./rows.ts";
import { canReorder, queuedRows, type QueueEntry } from "./slot-queue.ts";
import { isOpen, settleGroupToSettle, unpinned, type SectionKey, type Sections } from "./store.ts";
import type { Thread } from "./types.ts";

export const SECTION_LIMIT: Record<SectionKey, number> = { needs: 500, working: 500, unread: 200, seen: 200, snoozed: 200, settled: 60 };

/** Section header hint shared by both fronts. Only the desktop shows the `⇧E settle` keyboard hint (the phone has no keyboard). */
export function inboxSectionHint(k: SectionKey, list: Thread[], now: number, phone: boolean): string {
  if (k === "working") {
    const waiting = list.filter((t) => t.attention.state === "waiting").length;
    return waiting ? `${waiting} waiting` : "";
  }
  if (k === "seen") return !phone && list.length ? "⇧E settle" : "";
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
  autoHideAt?: Partial<Record<SectionKey, number>>;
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
  /** Your move sub-group headings by first thread id */
  heads: Record<string, string>;
  /** auto-hide deadline (ms) while open, else undefined */
  hideAt: number | undefined;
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
  const hint = inboxSectionHint(i.key, list, i.now, i.phone);
  const settleOffers = i.key === "needs" ? settleGroupToSettle(i.sec.needs) : { ids: [], any: false };
  const heads = i.key === "needs" ? needsHeads(shown) : {};
  const hideAt = open ? i.autoHideAt?.[i.key] : undefined;
  const hasMore = open && rows.length > shown.length + (ord ? inQueue.length : 0);
  return { list, rows, open, inQueue, ord, reorder, shown, hint, settleOffers, heads, hideAt, hasMore };
}

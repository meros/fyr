// V0.207, V0.open-row-glides: the list keeps its place. A stable order (`trackArrivals` and the order in store.ts) keeps
// a row from moving under the owner; a row that changes state moves at once, the open one too, and glides there; j/k
// walks from where the open row was (`stillRows`). One implementation for both fronts.
import { SECTIONS, groupOf, isPinned, isUnread, naturalAt, sectionOf, type Arrival, type SectionKey, type Sections } from "./inbox-order.ts";
import { needsGroupRank } from "./rows.ts";
import type { Thread } from "../../state/types/thread.ts";

/** The group whose order is arrival, or null (seen rows in Finished, Snoozed and Settled keep their own order). A thread
 *  the heavy-job queue holds is in Moving (V0.queue-in-moving), so it keeps its time there while it waits, runs and waits again. */
function arrivalKey(t: Thread, queued: ReadonlySet<string>): string | null {
  const k = sectionOf(t);
  if (k === "needs") return `needs:${needsGroupRank(t)}`;
  if (k && queued.has(t.id)) return "working";
  if (k === "working") return "working";
  if (k === "stopped") return isUnread(t) ? "stopped" : null;
  return isUnread(t) ? "unread" : null;
}

/** V0.stable-groups (V0.207 kept the Unread time the same way): when each thread came into its group. A thread that
 *  stays in its group keeps its time, so nothing it does moves it; one that comes in later gets `now`, so it goes last.
 *  On the first sight (an empty map: a reload) the time is the thread's own time. */
export function trackArrivals(prev: Readonly<Record<string, Arrival>>, threads: Record<string, Thread>, now: number, queued: ReadonlySet<string> = new Set()): Record<string, Arrival> {
  let prevCount = 0;
  for (const _ in prev) prevCount++;
  const first = prevCount === 0;
  const out: Record<string, Arrival> = {};
  let same = !first;
  let outCount = 0;
  for (const id in threads) {
    const t = threads[id];
    const key = arrivalKey(t, queued);
    if (!key) continue;
    outCount++;
    const p = prev[t.id];
    if (p && p.key === key) {
      out[t.id] = p;
    } else {
      same = false;
      out[t.id] = { key, at: first ? naturalAt(t) : Math.max(naturalAt(t), now) };
    }
  }
  return same && outCount === prevCount ? (prev as Record<string, Arrival>) : out;
}

/** The open row's place when it was opened. */
export interface RowPlace {
  id: string;
  section: SectionKey;
  index: number;
  /** V0.workspace-section: the workspace whose group it was a row of (section "workspaces") */
  group?: string;
}

const HELD: SectionKey[] = ["needs", "stopped", "seen", "working"];

/** The row's place among the sections, or null. */
export function placeOf(sec: Sections, id: string | null): RowPlace | null {
  if (!id) return null;
  for (const section of HELD) {
    const index = sec[section].findIndex((t) => t.id === id);
    if (index >= 0) return { id, section, index };
  }
  const at = groupOf(sec, id);
  if (at && !at.rest) return { id, section: "workspaces", index: sec.groups[at.goal].members.findIndex((t) => t.id === id), group: at.goal };
  return null;
}

function withPinned(out: Sections): Sections {
  out.pinned = SECTIONS.flatMap((s) => out[s.key].filter(isPinned));
  return out;
}

/**
 * What the list draws. `live` is the truth, and every other row is where `live` has it. `open` puts the open row back
 * in the place it had when it was opened, unless it left for Snoozed or Settled, or is gone.
 */
export function stillRows(live: Sections, open: RowPlace | null): Sections {
  if (!open) return live;
  // A workspace that no longer asks has its fixed row, but its place in Your move is where j goes on from.
  const row = HELD.flatMap((k) => live[k]).find((t) => t.id === open.id) ?? groupOf(live, open.id)?.thread ?? live.workspaces.find((t) => t.id === open.id && open.section !== "workspaces");
  if (!row || (open.group && !live.groups[open.group])) return live;
  const without = (l: Thread[]) => l.filter((t) => t.id !== open.id);
  const groups = Object.fromEntries(Object.entries(live.groups).map(([k, g]) => [k, { ...g, members: without(g.members), rest: without(g.rest) }]));
  const out: Sections = { ...live, groups };
  for (const k of HELD) out[k] = without(live[k]);
  if (open.group) {
    groups[open.group].members.splice(open.index, 0, row);
    return withPinned(out);
  }
  out[open.section] = [...out[open.section].slice(0, open.index), row, ...out[open.section].slice(open.index)];
  return withPinned(out);
}

/** The row to hold still on the screen: the one under the pointer, else the open row if it is in view, else the first
 *  row in view. At the very top with no pointer in the list there is none: a new row may then push the list down, so the
 *  owner sees it. V0.open-row-glides: the open row may move to another place, and the list does not chase it: the row
 *  above it stands in (else the one below), so the rows under it close the gap it leaves. */
export function anchorRow(o: { hovered: string | null; open: string | null; firstVisible: string | null; visible(id: string): boolean; scrollTop: number; besideOpen?: string | null }): string | null {
  const id = o.hovered ?? (o.scrollTop <= 0 ? null : o.open && o.visible(o.open) ? o.open : o.firstVisible);
  return id && id === o.open ? (o.besideOpen ?? null) : id;
}

/** V0.finish-debounce: how long a thread that stopped working stays in Moving before it shows as finished. A run that
 *  ends and starts again within it (a queued message, a Fyr line that wakes the agent) never blinks into Finished. */
export const FINISH_HOLD_MS = 5_000;

/** A thread held in Moving: when it left, and the attention it had there. */
export interface FinishHold {
  at: number;
  attention: Thread["attention"];
}

/**
 * V0.finish-debounce: the threads as the list shows them. A thread whose live section went from working to finished
 * (seen) within FINISH_HOLD_MS keeps its working attention. Any other move is at once: back to working, to Your move,
 * Snoozed or Settled. `last` is the previous live map; `next` is when the earliest hold ends, or null.
 */
export function steadyThreads(
  prev: Readonly<Record<string, FinishHold>>,
  last: Readonly<Record<string, Thread>> | null,
  threads: Record<string, Thread>,
  now: number,
): { threads: Record<string, Thread>; holds: Record<string, FinishHold>; next: number | null } {
  const holds: Record<string, FinishHold> = {};
  let out: Record<string, Thread> | null = null;
  let next: number | null = null;
  for (const id in threads) {
    const t = threads[id];
    if (t.attention?.section !== "seen") continue;
    const was = last?.[t.id]?.attention;
    const h = prev[t.id] ?? (was?.section === "working" ? { at: now, attention: was } : undefined);
    if (!h || now - h.at >= FINISH_HOLD_MS) continue;
    holds[t.id] = h;
    (out ??= { ...threads })[t.id] = { ...t, attention: h.attention };
    const end = h.at + FINISH_HOLD_MS;
    if (next === null || end < next) next = end;
  }
  return { threads: out ?? threads, holds, next };
}

/** V0.calm-chrome ("One hue, one meaning"): amber `--beam-wash` marks only a row landing in Needs you;
 *  moves into neutral sections (Working → Finished, Unread → Seen, etc.) use `--select`. */
export function washVarForSection(section: string | undefined): "--beam-wash" | "--select" {
  return section === "needs" ? "--beam-wash" : "--select";
}

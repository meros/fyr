// V0.status-home: the status screen, what the desktop shows with no thread open and the phone's Status screen. Pure: the
// headline, Your move with the one action each row offers, what moves now, and what happened since the owner last
// looked. home-ui.tsx draws it on both fronts.

import { allChanges, COLD_MS, finishedSince } from "../changes/board.ts";
import { clockTime, whenLabel } from "../../ui/format.ts";
import { onHold } from "../snooze-quiet/hold.ts";
import type { HostInfo } from "../hosts/hosts.ts";
import { wakeChip } from "../thread/offers.ts";
import { needsGroup, needsGroupRank, rowDetail, rowState } from "./rows.ts";
import type { Conn } from "../../state/store.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";

/** Without a last look (a first visit, cleared storage), Since you looked covers this long. */
export const HOME_LOOK_DEFAULT_MS = 24 * 3600_000;
/** A last look older than this is cut to it, so a week away is not a wall of entries. */
export const HOME_LOOK_MAX_MS = COLD_MS;

export interface HomeMove {
  thread: Thread;
  /** the bold word, as the inbox row says it */
  state: string;
  /** the reason after it, without what the word already says */
  meta: string;
  /** the button, which opens the thread where its card is: Answer, Review or Open */
  verb: string;
}

/** The threads whose move it is, in Your move's order: the group (Answer, Approve, Unblock, Settle), then
 *  the newest activity. Pinned ones included: a pin does not make a question go away. */
export function homeNeeds(threads: Thread[]): Thread[] {
  const seen = new Set<string>();
  const out: Thread[] = [];
  for (const t of threads) {
    if (t.attention.section !== "needs" || seen.has(t.id)) continue;
    seen.add(t.id);
    out.push(t);
  }
  const at = (t: Thread) => Date.parse(t.activityAt ?? t.updatedAt) || 0;
  return out.sort((a, b) => needsGroupRank(a) - needsGroupRank(b) || at(b) - at(a));
}

/** Your move's rows (V0.home-next-decision): each names its state, its reason and the one thing the owner does. The
 *  button opens the thread, where its card is: the next decision is read before it is acted on. */
export function homeMoves(needs: Thread[]): HomeMove[] {
  return needs.map((t) => {
    const g = needsGroup(t);
    const verb = g === "answer" ? "Answer" : g === "approve" ? "Review" : "Open";
    return { thread: t, state: rowState(t), meta: rowDetail(t), verb };
  });
}

/** What moves without the owner: the working threads, running ones first, then the longest running. What is on hold
 *  does not move (V0.hold-and-stopped). */
export function homeRunning(threads: Thread[]): Thread[] {
  const seen = new Set<string>();
  const out = threads.filter((t) => t.attention.section === "working" && !onHold(t) && !seen.has(t.id) && seen.add(t.id));
  const since = (t: Thread) => Date.parse(t.runStartedAt ?? t.updatedAt) || 0;
  return out.sort((a, b) => Number(b.running) - Number(a.running) || since(a) - since(b));
}

/** The line a running tile shows: what the agent says it does (V0.owner-words), the live activity, else why it waits (Waiting for CI), else its state. */
export function runningLine(t: Thread): string {
  return (t.running && (t.said || t.activity)) || rowState(t);
}

type LogKind = "merged" | "done" | "settled" | "failed";

interface LogEntry {
  at: string;
  kind: LogKind;
  /** the word before the text */
  word: string;
  text: string;
  thread: string;
}

const WORD: Record<LogKind, string> = { merged: "Merged", done: "Done", settled: "Settled", failed: "Failed" };

/** Since you looked: changes finished (merged or done), threads settled and threads that failed after `since`, newest
 *  first. A thread archived since is left out, as on the board. */
export function homeLog(threads: Record<string, Thread>, projects: Project[], since: number, now: number = Date.now()): LogEntry[] {
  // V0.cold-threads-client: never more than COLD_MS back, as the board; an older thread is cold, its row only.
  since = Math.max(since, now - COLD_MS);
  const after = (iso: string | null | undefined) => !!iso && Date.parse(iso) > since;
  const out: LogEntry[] = [];
  for (const i of finishedSince(threads, projects, new Date(since).toISOString(), {}, now)) {
    const kind: LogKind = i.change.done!.reason === "merged" ? "merged" : "done";
    const pr = i.change.pr?.number ? `#${i.change.pr.number} ` : "";
    out.push({ at: i.change.done!.at, kind, word: WORD[kind], text: `${pr}${i.change.title}`, thread: i.thread.id });
  }
  for (const t of Object.values(threads)) {
    if (t.archivedAt) continue;
    if (after(t.settledAt)) out.push({ at: t.settledAt!, kind: "settled", word: WORD.settled, text: t.title, thread: t.id });
    if (t.attention.state === "failed" && t.failure && after(t.failure.at ?? t.updatedAt)) {
      out.push({ at: t.failure.at ?? t.updatedAt, kind: "failed", word: WORD.failed, text: `${t.title}${t.failure.message ? `: ${t.failure.message}` : ""}`, thread: t.id });
    }
  }
  return out.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
}

/** The start of the window Since you looked covers: the last look, else a day; never more than a week. */
export function lookWindow(lastLook: number | null, now: number): number {
  if (lastLook === null || Number.isNaN(lastLook) || lastLook > now) return now - HOME_LOOK_DEFAULT_MS;
  return Math.max(lastLook, now - HOME_LOOK_MAX_MS);
}

/** V0.home-next-decision: what the status screen leads with. `off` when the browser has no answer from Fyr or no host
 *  answers (it must never pass for all clear), `next` when something needs the owner, else `clear`. */
export type HomeMode = "off" | "next" | "clear";

export function homeMode(o: { conn: Conn; hosts: Pick<HostInfo, "online">[]; needs: number }): HomeMode {
  if (o.conn === "offline" || (o.hosts.length > 0 && o.hosts.every((h) => !h.online))) return "off";
  return o.needs > 0 ? "next" : "clear";
}

/** V0.home-next-decision: the soonest armed wake-up on a thread in view, as its chip says it ("wakes 18:54", "wakes 9 Dec
 *  06:00"); null when none is ahead. */
export function nextWake(threads: Thread[], now: number): { thread: Thread; text: string } | null {
  let best: { thread: Thread; at: number } | null = null;
  for (const t of threads) {
    const at = Date.parse(t.wakes?.[0]?.at ?? "");
    if (Number.isNaN(at) || at <= now) continue;
    if (!best || at < best.at) best = { thread: t, at };
  }
  const chip = best && wakeChip({ wakes: [best.thread.wakes![0]] }, now);
  return best && chip ? { thread: best.thread, text: chip.text } : null;
}

/** V0.home-next-decision: the line under "Nothing needs you": "3 agents moving · next wakes 18:54", "Nothing moving". */
export function clearLine(moving: number, wake: string | null): string {
  const parts = [moving === 0 ? "Nothing moving" : moving === 1 ? "1 agent moving" : `${moving} agents moving`];
  if (wake) parts.push(`next ${wake}`);
  return parts.join(" · ");
}

/** V0.home-next-decision: why the screen is off, in the owner's words. With the browser offline it names no host; with
 *  hosts down it names them and since when (one host is not named, as on the rail, V0.140). */
export function offLine(o: { conn: Conn; hosts: Pick<HostInfo, "name" | "online" | "since">[] }): string {
  if (o.conn === "offline") return "This browser has no answer from Fyr. What you see is the last copy it read and may be out of date. It reconnects by itself.";
  const down = o.hosts.filter((h) => !h.online);
  const since = down.map((h) => Date.parse(h.since ?? "")).filter((n) => !Number.isNaN(n));
  const when = since.length ? ` since ${clockTime(new Date(Math.min(...since)).toISOString())}` : "";
  const who = o.hosts.length > 1 ? down.map((h) => h.name).join(", ") : "Your host";
  return `${who} ${down.length > 1 ? "have" : "has"} not answered${when}. What you see is the last copy Fyr read and may be out of date. Fyr tries again by itself.`;
}

/** V0.home-next-decision: hosts that do not answer while others do, for the line under the hero: "host-b is
 *  offline since 14:07". V0.owner-words: a fact, not an alarm: a laptop that sleeps is not broken. Empty when every host answers or when all are down (then the whole screen says so). */
export function partlyDown(hosts: Pick<HostInfo, "name" | "online" | "since">[], now: number = Date.now()): string[] {
  if (hosts.every((h) => !h.online)) return [];
  return hosts.filter((h) => !h.online).map((h) => `${h.name} is offline${h.since ? ` since ${whenLabel(h.since, now)}` : ""}`);
}

/** Midnight of `now`'s day, local time. */
export function startOfDay(now: number): number {
  const d = new Date(now);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
}

/** V0.day-chart: one merge on the day's chart. */
interface DayMerge {
  at: number;
  text: string;
  thread: string;
}

/** V0.day-chart: the day so far, for the Today block. */
export interface HomeDay {
  from: number;
  to: number;
  /** the open changes over the day, as steps: `open` holds from `at` until the next point; the first is at `from` */
  steps: { at: number; open: number }[];
  /** changes merged today, oldest first */
  merges: DayMerge[];
  /** changes opened today */
  opened: number;
  /** changes finished today (merged or the owner's Done) */
  finished: number;
  /** changes open now */
  open: number;
  /** threads started today */
  started: number;
  /** the most open changes at once today */
  peak: number;
}

/** V0.day-chart: the day from midnight to now. A change is open from its createdAt until its done.at or its thread's
 *  settledAt, whichever is first (V0.day-chart-settled); one opened before today and still open at midnight starts the
 *  line above zero. A thread archived is left out, as on the board. */
export function homeDay(threads: Record<string, Thread>, projects: Project[], now: number): HomeDay {
  const from = startOfDay(now);
  const ev: { at: number; d: number }[] = [];
  const merges: DayMerge[] = [];
  let open0 = 0;
  let opened = 0;
  let finished = 0;
  for (const i of allChanges(threads, projects)) {
    const c = i.change;
    const born = Date.parse(c.createdAt);
    const end = c.done ? Date.parse(c.done.at) : NaN;
    const settled = i.thread.settledAt ? Date.parse(i.thread.settledAt) : NaN;
    // A settled thread's work is put away: its change stops counting at the settle, if it was not done before.
    const close = Math.min(Number.isNaN(end) ? Infinity : end, Number.isNaN(settled) ? Infinity : settled);
    if (Number.isNaN(born) || born > now) continue;
    if (close <= from) continue;
    if (born <= from) open0++;
    else {
      opened++;
      ev.push({ at: born, d: 1 });
    }
    if (close <= now) ev.push({ at: Math.max(close, born), d: -1 });
    if (!Number.isNaN(end) && end > from && end <= now) {
      finished++;
      if (c.done!.reason === "merged") merges.push({ at: end, text: `${c.pr?.number ? `#${c.pr.number} ` : ""}${c.title}`, thread: i.thread.id });
    }
  }
  ev.sort((a, b) => a.at - b.at || a.d - b.d);
  const steps = [{ at: from, open: open0 }];
  let open = open0;
  let peak = open0;
  for (const e of ev) {
    open += e.d;
    peak = Math.max(peak, open);
    const last = steps[steps.length - 1];
    if (last.at === e.at) last.open = open;
    else steps.push({ at: e.at, open });
  }
  const started = Object.values(threads).filter((t) => !t.archivedAt && Date.parse(t.createdAt) > from).length;
  return { from, to: now, steps, merges: merges.sort((a, b) => a.at - b.at), opened, finished, open, started, peak };
}

/** V0.day-chart: the open changes at `at` (the step that holds then). */
export function openAt(day: HomeDay, at: number): number {
  let v = day.steps[0]?.open ?? 0;
  for (const s of day.steps) {
    if (s.at > at) break;
    v = s.open;
  }
  return v;
}

/** V0.day-chart: the hour marks on the day's axis, every 1, 2, 3 or 6 hours so there are at most `max`. */
export function hourTicks(from: number, to: number, max = 6): number[] {
  const span = (to - from) / 3600_000;
  const step = [1, 2, 3, 6].find((s) => span / s <= max) ?? 6;
  const out: number[] = [];
  for (let h = step; from + h * 3600_000 < to; h += step) out.push(from + h * 3600_000);
  return out;
}

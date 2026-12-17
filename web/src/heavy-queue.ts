// V0.heavy-queue: the host's one queue of heavy jobs, as GET /api/load sends it (`queue`): every job that runs, is
// paused, or waits for room, for memory or to run again after Fyr killed it, with one state and one order. The thread's
// row and header and the host's load card and sheet all read their words from here, so the fronts say the same.

import { gbText, type HostLoad } from "./host-load.ts";

export type HeavyState = "queued" | "held" | "turn" | "killed" | "running" | "paused" | "unadmitted";

export interface HeavyEntry {
  thread: string;
  state: HeavyState;
  class?: string;
  command?: string;
  why?: string;
  /** its place among the waiting jobs, from 1; absent when it does not wait */
  place?: number;
  since: string;
  /** its class's learned wall time and the estimated wait, in seconds; absent when not known */
  wallSec?: number;
  waitSec?: number;
  /** a running or paused job's memory, bytes */
  mem?: number;
  /** the owner pressed Run now */
  front?: boolean;
  /** the agent's tool call is still open, waiting for it */
  inCall?: boolean;
  /** Fyr's own tests (the deploy's, the updater's): they go first and nobody moves them */
  priority?: boolean;
  /** V0.late-admission: Fyr admitted it after it had started, when it was flagged and the host had room */
  late?: boolean;
}

/** The job waits: the owner can move it first or cancel it, and its thread is waiting, never finished. */
export const waits = (e: HeavyEntry): boolean => e.state === "queued" || e.state === "held" || e.state === "turn" || e.state === "killed";

/** "1st", "2nd", "3rd", "11th" */
export function ordinal(n: number): string {
  const t = n % 100;
  if (t >= 11 && t <= 13) return `${n}th`;
  return `${n}${["th", "st", "nd", "rd"][n % 10] ?? "th"}`;
}

/** "~3 min", "<1 min", "~1 h 20 min": an estimated wait, rounded up to the minute. */
export function waitText(sec: number): string {
  if (sec < 60) return "<1 min";
  const m = Math.ceil(sec / 60);
  if (m < 60) return `~${m} min`;
  return `~${Math.floor(m / 60)} h${m % 60 ? ` ${m % 60} min` : ""}`;
}

/** "1:20", "1:02:03": how long a job has run. */
export function clockText(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const two = (n: number) => String(n).padStart(2, "0");
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  return h ? `${h}:${two(m)}:${two(s % 60)}` : `${m}:${two(s % 60)}`;
}

/** What the job is: its class, else the command of undeclared work. */
export const jobName = (e: HeavyEntry): string => e.class || e.command || "heavy job";

/** The one line of a job, the same on the row, the header and the host's list:
 *  "Queued 2nd · make test · ~3 min", "Held: memory short · make test", "Running · make test · 1:20 · 2.1 GB",
 *  "Running, admitted late · yarn smoke · 0:40", "Paused: memory · make test", "Killed · reruns when memory recovers · make test". */
export function entryText(e: HeavyEntry, now: number): string {
  const what = jobName(e);
  const est = e.waitSec ? ` · ${waitText(e.waitSec)}` : "";
  const place = e.place ? ` ${ordinal(e.place)}` : "";
  switch (e.state) {
    case "queued":
      return `Queued${place} · ${what}${est}`;
    case "held":
      return `Held: memory short · ${what}`;
    case "turn":
      return `Next after memory recovered${place} · ${what}${est}`;
    case "killed":
      return `Killed · reruns when memory recovers · ${what}`;
    case "running": {
      const start = Date.parse(e.since);
      const ran = Number.isFinite(start) ? ` · ${clockText((now - start) / 1000)}` : "";
      const grow = e.why?.startsWith("waiting to grow") ? ` · ${e.why}` : "";
      return `Running${e.late ? ", admitted late" : ""} · ${what}${ran}${e.mem ? ` · ${gbText(e.mem)}` : ""}${grow}`;
    }
    case "paused":
      return `Paused: memory · ${what}`;
    case "unadmitted":
      return `Not admitted · ${what}${e.mem ? ` · ${gbText(e.mem)}` : ""}`;
  }
}

/** A thread's job in the hosts' queues, with its host; null when it has none or the host sends no queue. */
export function threadEntry(list: HostLoad[], id: string): { host: HostLoad; entry: HeavyEntry } | null {
  for (const h of list) {
    const e = h.queue?.find((x) => x.thread === id);
    if (e) return { host: h, entry: e };
  }
  return null;
}

/** Whether a host sends the one queue (an older host does not: the row falls back to its pool's words). */
export const hasQueue = (list: HostLoad[], id: string): boolean => list.some((h) => h.queue !== undefined && h.threads?.some((t) => t.id === id));

/** A host's queue as its list shows it: the waiting jobs first, in their order, then the running, paused and undeclared
 *  ones; Fyr's own tests stay in it, marked, with no actions. */
export function hostQueue(h: HostLoad): HeavyEntry[] {
  const q = h.queue ?? [];
  const w = q.filter(waits).sort((a, b) => (a.place ?? 0) - (b.place ?? 0));
  return [...w, ...q.filter((e) => !waits(e))];
}

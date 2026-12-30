// V0.calm-line-view: the threads that wait for a calm computer, as GET /api/load sends them (`calm`): who has the quiet or
// gets it next, then the waiting ones in their order. The load card, the rail's row and the phone's strip read their
// words from here, so both fronts say the same.

import type { HostLoad } from "./host-load.ts";

export interface CalmEntry {
  thread: string;
  /** "quiet": a few minutes without other heavy jobs; "start": begins work; absent: any calm moment */
  kind?: "quiet" | "start";
  state: "waiting" | "clearing" | "quiet";
  /** its place among the waiting ones, from 1 */
  place?: number;
  since: string;
  /** when the quiet ends, or a clearing at the latest */
  until?: string;
  minutes?: number;
  why?: string;
  /** the owner moved it first */
  first?: boolean;
  /** heavy jobs that wait for this quiet */
  held?: number;
}

const clock = (iso: string | undefined): string => {
  const d = new Date(iso ?? "");
  return Number.isNaN(d.getTime()) ? "" : `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

const heldText = (n: number | undefined): string => (n ? ` ${n} heavy ${n === 1 ? "job waits" : "jobs wait"} for it.` : "");

/** What the entry wants, or has: "Has the quiet until 14:05. 2 heavy jobs wait for it.", "Wants 5 min of quiet". */
export function calmText(e: CalmEntry): string {
  if (e.state === "quiet") return `Has the quiet until ${clock(e.until)}.${heldText(e.held)}`;
  if (e.state === "clearing") return `Gets the quiet as soon as the running heavy jobs end.${heldText(e.held)}`;
  if (e.kind === "quiet") return `Wants ${e.minutes ?? 5} min of quiet`;
  if (e.kind === "start") return "Starts work when there is room";
  return "Goes on when the computer is calm";
}

/** Why a waiting entry waits, as a sentence; null while Fyr has not looked at it yet. */
export function calmWhy(e: CalmEntry): string | null {
  if (e.state !== "waiting" || !e.why) return null;
  return `Waits: ${e.why}`;
}

/** The rail's and the strip's words while a quiet runs: "quiet until 14:05"; null else. */
export function quietNews(h: Pick<HostLoad, "calm">): string | null {
  const e = h.calm?.find((x) => x.state === "quiet");
  return e ? `quiet until ${clock(e.until)}` : null;
}

// SPEC 0.5 V0.147: a stall the host's watchdog saw (a lock held or a request running past 10 s), or the exit after
// the engine's lock stayed stuck past 10 min (V0.181; it was 2 min). One line, in words, with the dump's file under Details.

export interface StallInfo {
  /** the host it happened on; a host's own state leaves it out */
  host?: string;
  at: string;
  /** the longest holder, as the watchdog wrote it */
  what: string;
  /** the goroutine dump on that host */
  file: string;
  /** fyrd ended after this dump and the launcher started it again */
  exiting: boolean;
}

/** A stall from the wire, or null when it is not one. */
export function decodeStall(raw: unknown, host?: string): StallInfo | null {
  if (!raw || typeof raw !== "object") return null;
  const r = raw as Record<string, unknown>;
  if (typeof r.at !== "string") return null;
  const h = typeof r.host === "string" && r.host ? r.host : host;
  return { ...(h ? { host: h } : {}), at: r.at, what: typeof r.what === "string" ? r.what : "", file: typeof r.file === "string" ? r.file : "", exiting: r.exiting === true };
}

/** V0.owner-words: a stall is on every screen this long; after that it is over, and Settings keeps it. */
const STALL_NEWS_MS = 30 * 60_000;

/** The newest stall after the dismissed time, or null. Dismissing hides every stall up to the one it hid, on every
 *  host: remembering only that one stall let × show the next host's older stall, and dismissing that one brought the
 *  first back (V0.stall-dismiss-all). `dismissed` is the time the owner dismissed up to; a key from before
 *  (`host@time`) is read by its time. */
export function shownStall(list: StallInfo[], dismissed: string | null, now: number): StallInfo | null {
  const upTo = dismissedUpTo(dismissed);
  let best: StallInfo | null = null;
  for (const s of list) {
    const t = Date.parse(s.at);
    if (now - t > STALL_NEWS_MS || (upTo !== null && !(t > upTo))) continue;
    if (!best || t > Date.parse(best.at)) best = s;
  }
  return best;
}

/** What × stores: the shown stall's time. */
export function stallKey(s: StallInfo): string {
  return s.at;
}

function dismissedUpTo(v: string | null): number | null {
  if (!v) return null;
  const t = Date.parse(v.slice(v.lastIndexOf("@") + 1));
  return Number.isNaN(t) ? null : t;
}

function hhmm(iso: string): string {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

/** The banner's sentence and its details. */
export function stallLine(s: StallInfo, multiHost: boolean): { text: string; more: string } {
  const where = multiHost && s.host ? ` on ${s.host}` : "";
  const text = s.exiting
    ? `Fyr was stuck and restarted itself at ${hhmm(s.at)}${where}; no turn was lost`
    : `Fyr stalled at ${hhmm(s.at)}${where}: a step took over 10 s`;
  const more = [s.what && `Held longest: ${s.what}`, s.file && `Goroutine dump: ${s.file}`, "Hand the dump to an agent to find the cause."].filter(Boolean).join("\n");
  return { text, more };
}

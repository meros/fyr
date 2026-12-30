// V0.sleep-hold: Fyr froze the heavy jobs before the computer slept and holds them after the wake until the owner is back
// and the computer is calm. The host sends `wake: {phase, since, woke, until, jobs, wait}` while it holds them; the
// front carries it on the host's row (hosts[].wake). The banner says what the jobs wait for and lets them go on now.
import { clockTime } from "../../ui/format.ts";

export interface HostWake {
  phase: "asleep" | "waking" | "release";
  /** what it waits for now: the sleep to end, the owner's unlock, a calm minute, or nothing (going on one by one) */
  wait: "sleep" | "unlock" | "calm" | "release";
  /** RFC 3339: when the jobs froze, when the computer woke, when they go on at the latest */
  since?: string;
  woke?: string;
  until?: string;
  /** how many pieces of heavy work are held */
  jobs: number;
}

const PHASES = ["asleep", "waking", "release"];
const WAITS = ["sleep", "unlock", "calm", "release"];

export function decodeWake(raw: unknown): HostWake | undefined {
  if (!raw || typeof raw !== "object") return undefined;
  const r = raw as Record<string, unknown>;
  if (typeof r.phase !== "string" || !PHASES.includes(r.phase)) return undefined;
  const str = (v: unknown) => (typeof v === "string" && v ? v : undefined);
  const wait = typeof r.wait === "string" && WAITS.includes(r.wait) ? (r.wait as HostWake["wait"]) : "calm";
  const out: HostWake = { phase: r.phase as HostWake["phase"], wait, jobs: typeof r.jobs === "number" && r.jobs > 0 ? r.jobs : 0 };
  for (const k of ["since", "woke", "until"] as const) {
    const v = str(r[k]);
    if (v) out[k] = v;
  }
  return out;
}

/** The banner's line: what waits and for what, in the owner's words. */
export function wakeLine(host: string, w: HostWake, multiHost: boolean): string {
  const on = multiHost ? ` on ${host}` : "";
  const what = w.jobs === 1 ? "1 heavy job" : w.jobs > 1 ? `${w.jobs} heavy jobs` : "Heavy jobs";
  const latest = w.until ? `, at the latest at ${clockTime(w.until)}` : "";
  switch (w.wait) {
    case "sleep":
      return `${what}${on} stand still while the computer sleeps`;
    case "unlock":
      return `${what}${on} wait while the computer wakes up: they go on a minute after you unlock${latest}`;
    case "release":
      return `${what}${on} go on one by one after the wake`;
    default:
      return `${what}${on} wait while the computer wakes up: they go on once it has been calm for a minute${latest}`;
  }
}

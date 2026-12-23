// V0.freeze-all: the owner's freeze of all work on a host. The host sends `freeze: {on, since}` while it holds; the
// front carries it on the host's row (hosts[].freeze). The banner names each frozen host and thaws it on a press.
import { dayTime } from "../../ui/format.ts";

export interface HostFreeze {
  on: true;
  /** RFC 3339: when the owner froze it */
  since?: string;
}

export function decodeFreeze(raw: unknown): HostFreeze | undefined {
  if (!raw || typeof raw !== "object" || (raw as { on?: unknown }).on !== true) return undefined;
  const since = (raw as { since?: unknown }).since;
  return { on: true, ...(typeof since === "string" && since ? { since } : {}) };
}

/** "All work is frozen since 14:20" / "All work on desk is frozen since 14:20"; one host's line. */
export function freezeLine(host: string, f: HostFreeze, multiHost: boolean, now: number): string {
  const at = f.since ? dayTime(f.since, now) : "";
  return `All work${multiHost ? ` on ${host}` : ""} is frozen${at ? ` since ${at}` : ""}: agents, their jobs and Fyr's merges wait until you unfreeze`;
}

/** What the owner's press does, said on the switch's row. */
export const FREEZE_HOW =
  "Freezes every agent and the jobs they run on this host at once, and holds every message, wake-up, merge train, auto-merge, auto-deploy and update until you unfreeze. Messages you send meanwhile wait and go when you unfreeze.";

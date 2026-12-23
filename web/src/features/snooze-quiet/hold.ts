// V0.hold-and-stopped: a thread on hold (someone said "wait"), and the holds as groups in Moving without you: one line per
// holder, with one Resume for all of it. Pure; the desktop inbox and the phone inbox draw the same.
import type { ThreadCommands } from "../../state/commands.ts";
import { isAvailable } from "../../state/store.ts";
import type { Thread } from "../../state/types/thread.ts";

/** The host shows this thread as on hold. One that still works (it was told to stop) shows its work until it did. */
export function onHold(t: Pick<Thread, "attention">): boolean {
  return t.attention?.section === "working" && t.attention.group === "hold";
}

/** The thread whose agent put it on hold, or "" when the owner or its own agent did. */
function holder(t: Thread): string {
  const h = t.hold;
  return h?.by === "agent" && h.from && h.from !== t.id ? h.from : "";
}

/** Where a row of Moving goes: what moves first, then each holder's threads together, the owner's holds before. */
export function compareHold(a: Thread, b: Thread): number {
  const ha = onHold(a);
  const hb = onHold(b);
  if (!ha || !hb) return Number(ha) - Number(hb);
  const ka = holder(a);
  const kb = holder(b);
  return ka < kb ? -1 : ka > kb ? 1 : 0;
}

/** Why it is on hold, for the row under its group's line, which already says who holds it. */
export function holdWhy(t: Thread): string {
  return t.hold?.why || "On hold";
}

export interface HoldHead {
  /** "On hold by Release lead · 12 threads" */
  label: string;
  /** the threads its Resume all takes, also those past the section's limit */
  ids: string[];
}

/** The line above the first drawn row of each holder, by that row's id. `all` is the section's rows, drawn or not. */
export function holdHeads(shown: readonly Thread[], all: readonly Thread[]): Record<string, HoldHead> {
  const out: Record<string, HoldHead> = {};
  const seen = new Set<string>();
  for (const t of shown) {
    if (!onHold(t)) continue;
    const k = holder(t);
    if (seen.has(k)) continue;
    seen.add(k);
    const group = all.filter((x) => onHold(x) && holder(x) === k);
    const who = k ? ` by ${t.hold?.fromTitle || "another thread"}` : "";
    out[t.id] = {
      label: `On hold${who} · ${group.length} ${group.length === 1 ? "thread" : "threads"}`,
      ids: group.filter((x) => isAvailable(x, "thread.resume")).map((x) => x.id),
    };
  }
  return out;
}

/** Resume all, on both fronts: ends the hold of `ids` and says how many went on (a refusal has its own toast). */
export async function resumeHeld(cmds: Pick<ThreadCommands, "run" | "notify">, ids: string[]): Promise<void> {
  const n = await cmds.run("thread.resume", ids);
  if (n === ids.length) cmds.notify(n === 1 ? "Resumed" : `Resumed ${n} threads`);
}

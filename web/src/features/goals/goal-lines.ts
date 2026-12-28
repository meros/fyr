// V0.goal-progress (docs/INFORMATION.md): the lines of a goal's page: what a point is at, what a thread of the goal does,
// and what the lead last said. Pure. The states and counts are the host's (goalview.go); the lead's words are its own
// message, never a text made for this page. Apart from goals.ts, which the store reads: tasks.ts reads the store.
import { whenLabel } from "../../ui/format.ts";
import type { Thread } from "../../state/types/thread.ts";
import { stateLine } from "../inbox/rows.ts";
import { workingLine } from "../thread/tasks.ts";
import { goalThreads, type Goal, type GoalPoint } from "./goals.ts";

/** What a thread of the goal is at. A run says what the agent says it does, never "Thinking" or a tool call's words alone. */
export function threadLine(t: Thread): string {
  if (t.attention.section !== "working" || t.attention.state !== "working") return stateLine(t);
  return t.said ? plainLine(workingLine(t)) : "Working";
}

/** The threads behind a point, those that wait for the owner first. */
export function pointThreads(g: Goal, p: GoalPoint, threads: Record<string, Thread>): Thread[] {
  const ids = new Set([
    ...p.threads,
    ...p.changes.flatMap((c) => (c.off ? [] : [c.thread])),
    ...p.runs.flatMap((r) => (r.off ? [] : [r.thread])),
  ]);
  return goalThreads({ ...g, threads: g.threads.filter((id) => ids.has(id)) }, threads);
}

const changes = (n: number) => (n === 1 ? "1 change" : `${n} changes`);

/** Active linked Run card proofs on a point, paired with their thread offer and last run. */
export interface PointRunProof {
  thread: string;
  action: string;
  why: string;
  command: string;
  status: "ok" | "running" | "failed" | "waiting";
  at?: string;
}

export function pointRunProofs(p: GoalPoint, threads: Record<string, Thread>): PointRunProof[] {
  const out: PointRunProof[] = [];
  for (const l of p.runs) {
    if (l.off) continue;
    const t = threads[l.thread];
    const offer = t?.offers.find((o) => o.id === l.action);
    const run = [...(t?.runs ?? [])].reverse().find((r) => r.action === l.action);
    const why = offer?.why || offer?.label || run?.label || "Run command";
    const command = offer?.command || "";
    let status: PointRunProof["status"] = "waiting";
    let at = l.okAt;
    if (run) {
      if (run.running) status = "running";
      else if (run.ok) {
        status = "ok";
        at = run.endedAt ?? run.at;
      } else {
        status = "failed";
        at = run.endedAt ?? run.at;
      }
    } else if (l.okAt) {
      status = "ok";
    }
    out.push({ thread: l.thread, action: l.action, why, command, status, at });
  }
  return out;
}

/** The line under a point: how far it is, then what happens, waits or is missing now. The two parts stand apart, since
 *  the page puts the way to the threads between them, where no cut line hides it. */
export function pointLine(g: Goal, p: GoalPoint, threads: Record<string, Thread>, now: number): [far: string, now: string] {
  if (p.state === "done") {
    if (p.check) return ["You ticked it", p.tickedAt ? whenLabel(p.tickedAt, now) : ""];
    const at = p.changes.flatMap((c) => c.landedAt ?? []).sort().at(-1);
    if (p.landed) return [`${changes(p.landed)} landed`, at ? whenLabel(at, now) : ""];
    const okRunAt = p.runs.flatMap((r) => (!r.off && r.okAt ? [r.okAt] : [])).sort().at(-1);
    if (p.runs.some((r) => !r.off)) return ["Proven by Run", okRunAt ? whenLabel(okRunAt, now) : ""];
    return ["Done", at ? whenLabel(at, now) : ""];
  }
  const far = p.landed && p.landed === p.work ? `${changes(p.landed)} landed` : p.work > 1 ? `${p.landed} of ${changes(p.work)} landed` : "";
  const t = p.open ? threads[p.open] : undefined;
  return [far, nowLine(g, p, t)];
}

function nowLine(g: Goal, p: GoalPoint, t: Thread | undefined): string {
  if (g.finishedAt) return p.missing || (p.check ? "Not ticked" : p.begun ? "Not done" : "No work was linked to it");
  if (p.state === "yours") return p.check && t?.attention.section !== "needs" ? "The work is done: only you can tell" : t ? stateLine(t) : "Your move";
  if (p.state === "moving" && t) {
    const line = threadLine(t);
    return line === "Working" ? `Working: ${t.title || "Untitled"}` : line;
  }
  if (p.missing) return p.missing;
  if (p.check) return p.begun ? "Only you can tell, once its work is done" : "Only you can tell, once the rest is done";
  return p.begun ? "Nobody works on it now" : "Not started";
}

/** A message's first line without its Markdown marks. */
export function plainLine(s: string): string {
  return s
    .replace(/^\s*(#{1,6}|[-*>])\s+/, "")
    .replace(/\[([^\]]+)\]\([^)\s]+\)/g, "$1")
    .replace(/(\*\*|__|`)/g, "")
    .trim();
}

/** The start of the lead's last message, "" before it wrote one. */
export const leadSays = (lead: Thread | undefined): string => plainLine(lead?.said || lead?.summary || "");

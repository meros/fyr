// V0.agent-plan: the agent's own list of steps (claude's to-do list, an ACP agent's plan), as the thread carries it.
import type { PlanStepDTO } from "../../state/types/thread.ts";

export interface PlanView {
  done: number;
  total: number;
  /** the step the agent works on now: the first active one, else the first not done; absent when every step is done */
  current?: PlanStepDTO;
}

export function planView(steps: PlanStepDTO[] | null | undefined): PlanView {
  const s = steps ?? [];
  const done = s.filter((x) => x.status === "done").length;
  const current = s.find((x) => x.status === "active") ?? s.find((x) => x.status !== "done");
  return { done, total: s.length, current };
}

/** The strip shows while a step is left, and while the run goes after the last one is done; a finished list of a
 *  finished run says nothing new. */
export function planShows(steps: PlanStepDTO[] | null | undefined, running: boolean): boolean {
  const v = planView(steps);
  return v.total > 0 && (v.done < v.total || running);
}

/** The one line: "Step 3 of 5 · Writing the fix", or "5 of 5 steps done". */
export function planLine(steps: PlanStepDTO[] | null | undefined): string {
  const v = planView(steps);
  if (!v.total) return "";
  if (!v.current) return `${v.total} of ${v.total} steps done`;
  return `Step ${Math.min(v.done + 1, v.total)} of ${v.total} · ${v.current.text}`;
}

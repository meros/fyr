// Pure summary & icon helpers for the merged ActivityBar (Plan + Subagents, Decision 0049 Pillar 1.2).
import { planLine, planShows, planView } from "./plan.ts";
import { agentsIcon, agentsSummary, helpers } from "./tasks.ts";
import type { PlanStepDTO, TaskDTO } from "../../state/types/thread.ts";

export interface ActivityBarModel {
  hasPlan: boolean;
  hasTasks: boolean;
  summary: string;
  title: string;
  icon: "working" | "waiting" | "settled" | "failed" | "seen";
  /** 0..100 progress width when a plan is shown. */
  progressPct: number | null;
}

/** Build the single compact ActivityBar summary merging PlanStrip and AgentsStrip. */
export function activityBarModel(steps: PlanStepDTO[] | undefined, all: TaskDTO[], running: boolean): ActivityBarModel | null {
  const tasks = helpers(all);
  const hasPlan = planShows(steps, running);
  // V0.owner-words: helpers show while one runs. Once they ended, each is a line in the conversation, and the count is in
  // the thread's details; a strip about them, red for one that failed long ago, says nothing of now.
  const hasTasks = tasks.some((t) => t.status === "running");
  if (!hasPlan && !hasTasks) return null;

  if (hasPlan && hasTasks) {
    const pv = planView(steps!);
    const runningTasks = tasks.filter((t) => t.status === "running").length;
    const subLabel = `${runningTasks} ${runningTasks === 1 ? "subagent" : "subagents"}`;
    const summary = `Plan · ${pv.done}/${pv.total} · ${subLabel}`;
    const title = `${planLine(steps!)} · ${agentsSummary(tasks)}`;
    const icon = "working" as const;
    return {
      hasPlan: true,
      hasTasks: true,
      summary,
      title,
      icon,
      progressPct: (100 * pv.done) / Math.max(pv.total, 1),
    };
  }

  if (hasPlan) {
    const pv = planView(steps!);
    const line = planLine(steps!);
    return {
      hasPlan: true,
      hasTasks: false,
      summary: line,
      title: line,
      icon: pv.current ? "working" : "settled",
      progressPct: (100 * pv.done) / Math.max(pv.total, 1),
    };
  }

  const line = agentsSummary(tasks);
  return {
    hasPlan: false,
    hasTasks: true,
    summary: line,
    title: line,
    icon: agentsIcon(tasks),
    progressPct: null,
  };
}

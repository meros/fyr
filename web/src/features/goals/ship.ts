// Decision 0054, V0.workspace-stacks-ui: Selective per-branch `Ship local changes…` pure model.
// Never combines branches into 1 PR (ADR 0054); inspects each workspace branch with unpushed commits (with or without
// an existing PR), flags running or dirty branches, and computes default stack/workspace merge ordering.

import type { Change } from "../../state/types/change.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { findProject, projectOf, recordOf } from "../projects/projects.ts";
import type { Stack } from "../projects/stacks.ts";
import { changeList, ended, isDone } from "../thread/offers.ts";
import type { Goal } from "./goal-decode.ts";

export interface ShipCandidate {
  key: string;
  thread: Thread;
  change: Change;
  project?: Project;
  projectId: string;
  projectName: string;
  branch: string;
  prNumber?: number;
  unpushedCount: number;
  dirty: boolean;
  dirtyCount: number;
  running: boolean;
  hasDecision: boolean;
  disabledReason: string | null;
  actionLabel: string;
  selectable: boolean;
}

function leadingInt(reason: string | undefined): number {
  const m = /^(\d+)/.exec((reason ?? "").trim());
  return m ? Number(m[1]) : 0;
}

/** Ordered canonical project IDs for shipping: Stack.Projects when attached, else ws.Projects. */
export function shipProjectOrder(g: Goal, stack?: Stack): string[] {
  if (stack?.projects.length) return stack.projects.map((sp) => sp.projectId);
  return [...g.projects];
}

/** Collect deduplicated workspace branches with local unpushed commits (or working branches without a PR), ordered by
 *  Stack.Projects (or ws.Projects) then branch name. */
export function shipCandidates(g: Goal, threads: Record<string, Thread>, projects: Project[], stack?: Stack): ShipCandidate[] {
  const raw: { thread: Thread; change: Change }[] = [];
  for (const tid of g.threads) {
    const t = threads[tid];
    if (!t || t.archivedAt) continue;
    for (const c of changeList(t)) {
      if (ended(c.phase) || isDone(c)) continue;
      if (!c.branch && !c.pr) continue;
      const pushedCond = (c.conditions ?? []).find((k) => k.type === "pushed" && k.status === "pending");
      const localUnpushed = !!pushedCond || (c.phase === "working" && !!c.branch && !c.pr);
      if (!localUnpushed) continue;
      raw.push({ thread: t, change: c });
    }
  }
  const followed = new Set(raw.map((x) => x.change.observed).filter((id): id is string => !!id));
  const seen = new Set<string>();
  const dedup: { thread: Thread; change: Change }[] = [];
  for (const item of raw) {
    const { change: c, thread: t } = item;
    if (c.threads && followed.has(c.id)) continue;
    const key = c.threads ? c.id : `${t.id}/${c.id}`;
    if (seen.has(key)) continue;
    seen.add(key);
    dedup.push(item);
  }

  const order = shipProjectOrder(g, stack);
  const rankOf = (pid: string): number => {
    const idx = order.indexOf(pid);
    if (idx >= 0) return idx;
    const canon = findProject(projects, pid)?.id;
    if (canon) {
      const ci = order.findIndex((id) => (findProject(projects, id)?.id ?? id) === canon);
      if (ci >= 0) return ci;
    }
    return 1e6;
  };

  const out: ShipCandidate[] = dedup.map(({ thread: t, change: c }) => {
    const pushedCond = (c.conditions ?? []).find((k) => k.type === "pushed" && k.status === "pending");
    const cleanCond = (c.conditions ?? []).find((k) => k.type === "clean" && k.status === "pending");
    const unpushedCount = leadingInt(pushedCond?.reason);
    const dirty = !!cleanCond;
    const dirtyCount = leadingInt(cleanCond?.reason);
    const running = t.running || t.tasks.some((tk) => tk.status === "running");
    const hasDecision = t.decisions.length > 0;
    const prNumber = c.pr?.state === "OPEN" || (c.pr && !c.pr.state) ? c.pr.number : undefined;
    const branch = c.branch || c.title || c.key;
    const proj = projectOf(t, projects);
    const projectId = t.projectId || proj?.id || "";
    const projectName = proj?.name || t.project || "Other";

    const disabledReason = running
      ? "Still working"
      : dirty
        ? "Uncommitted edits"
        : hasDecision
          ? "Waiting for your answer"
          : null;

    let actionLabel: string;
    if (prNumber) {
      actionLabel =
        unpushedCount === 1
          ? `Push 1 new commit to PR #${prNumber}`
          : unpushedCount > 1
            ? `Push ${unpushedCount} new commits to PR #${prNumber}`
            : `Push new commits to PR #${prNumber}`;
    } else {
      actionLabel = "Push & open PR";
    }

    return {
      key: `${t.id}/${c.id}`,
      thread: t,
      change: c,
      project: proj,
      projectId,
      projectName,
      branch,
      ...(prNumber ? { prNumber } : {}),
      unpushedCount,
      dirty,
      dirtyCount,
      running,
      hasDecision,
      disabledReason,
      actionLabel,
      selectable: !disabledReason,
    };
  });

  return out.sort((a, b) => rankOf(a.projectId) - rankOf(b.projectId) || a.branch.localeCompare(b.branch));
}

/** Distinct project display names in canonical Stack/Workspace order for the `Merge in stack order` toggle. */
export function shipOrderNames(g: Goal, projects: Project[], stack?: Stack): string[] {
  const ids = shipProjectOrder(g, stack);
  const out: string[] = [];
  const seen = new Set<string>();
  for (const pid of ids) {
    const pr = recordOf(projects, pid) ?? findProject(projects, pid);
    const name = pr?.name;
    if (name && !seen.has(name)) {
      seen.add(name);
      out.push(name);
    }
  }
  return out;
}

export function shipOrderLabel(names: readonly string[]): string {
  return names.length >= 2 ? `Merge in stack order (${names.join(" → ")})` : "Merge in stack order";
}

export function commitPrompt(branch: string, purpose: "ship" | "try"): string {
  return purpose === "try"
    ? `Please commit your uncommitted edits on \`${branch}\` so I can try the workspace build.`
    : `Please commit your uncommitted edits on \`${branch}\` so I can ship it.`;
}

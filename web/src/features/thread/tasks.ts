// Background work (SPEC 0.5 V0.16): subagents and background tasks of a thread. Pure.

import type { TaskDTO, Thread } from "../../state/types/thread.ts";
import { clockTime, relTime, span } from "../../ui/format.ts";
import { holdWhy, onHold } from "../snooze-quiet/hold.ts";

function ts(s: string | null | undefined): number {
  const n = s ? Date.parse(s) : NaN;
  return Number.isNaN(n) ? 0 : n;
}

/** Running tasks first, then newest started first. */
export function orderTasks(tasks: TaskDTO[] | null | undefined): TaskDTO[] {
  return [...(tasks ?? [])].sort((a, b) => {
    const ra = a.status === "running" ? 0 : 1;
    const rb = b.status === "running" ? 0 : 1;
    return ra - rb || ts(b.startedAt) - ts(a.startedAt) || a.id.localeCompare(b.id);
  });
}

interface TaskGroups {
  /** always shown */
  running: TaskDTO[];
  /** shown behind "N finished" until expanded */
  ended: TaskDTO[];
}

export function groupTasks(tasks: TaskDTO[] | null | undefined): TaskGroups {
  const all = orderTasks(tasks);
  return { running: all.filter((t) => t.status === "running"), ended: all.filter((t) => t.status !== "running") };
}

function agentsLabel(n: number): string {
  return n === 1 ? "1 agent" : `${n} agents`;
}

/** V0.195: a Bash the agent left running; the CLI reports foreground ones as tasks too. */
function isCommand(t: TaskDTO): boolean {
  return t.status === "running" && !!t.background && t.type === "local_bash";
}

/** V0.owner-words-rest: a command the run itself waits for is what the working line already says, not a helper of the
 *  agent; the CLI reports it as a task too (V0.195). */
export function helpers(tasks: TaskDTO[] | null | undefined): TaskDTO[] {
  return (tasks ?? []).filter((t) => t.type !== "local_bash" || !!t.background);
}

/** What the running tasks are called: agents, or background commands when any is one. */
function runningLabel(running: TaskDTO[]): string {
  const commands = running.filter(isCommand).length;
  if (!commands) return agentsLabel(running.length);
  return running.length === 1 ? "1 background command" : `${running.length} background tasks`;
}

/** V0.stall-on-row (1): "Waiting on <task>: no progress for 35 min" while a background command Fyr found quiet waits,
 * else "". It leads the line, so the cut end of a row never hides it; without a clock it is the host's reason. */
function stallLine(running: TaskDTO[], now?: number): string {
  const quiet = running.filter((t) => isCommand(t) && t.quietSince).sort((a, b) => ts(a.quietSince) - ts(b.quietSince))[0];
  if (!quiet) return "";
  const head = `Waiting on ${quiet.description || quiet.id}: no progress`;
  return now === undefined ? head : `${head} for ${span(now - ts(quiet.quietSince))}`;
}

/** "143k", "1.2M", "980". */
export function compactCount(n: number | null | undefined): string {
  const v = Math.max(0, Math.round(n ?? 0));
  if (v < 1000) return String(v);
  if (v < 1_000_000) return `${Math.round(v / 1000)}k`;
  return `${(v / 1_000_000).toFixed(1).replace(/\.0$/, "")}M`;
}

/** "14 tools · 143k" (tokens). */
export function taskStats(t: TaskDTO): string {
  const tools = t.toolUses ?? 0;
  const parts = [`${compactCount(tools)} ${tools === 1 ? "tool" : "tools"}`];
  if (t.tokens) parts.push(compactCount(t.tokens));
  return parts.join(" · ");
}

/** What the task is doing now, or how it ended. V0.stop-ends-background: a stopped or failed task says so first; the
 * CLI's summary of a stopped agent is only its description, which reads as a finished one. */
export function taskLine(t: TaskDTO): string {
  if (t.status === "running") {
    if (t.quietSince) return `No progress since ${clockTime(t.quietSince)}`;
    return t.activity || (t.background ? "Running" : "Starting");
  }
  // V0.stall-on-row (2): ended, its report still on its way, or lost.
  if (t.reportLost) return "Its report will not come";
  if (t.reportDue) return "Report due";
  if (t.status === "completed") return t.summary || t.activity || "Finished";
  const word = t.status === "failed" ? "Failed" : "Stopped";
  const why = t.summary && t.summary !== t.description ? t.summary : "";
  return why ? `${word} · ${why}` : word;
}

/** V0.stop-ends-background: how the ended tasks ended, "3 finished" or "1 finished, 3 stopped". */
export function endedLabel(ended: TaskDTO[]): string {
  const n = (s: TaskDTO["status"]) => ended.filter((t) => t.status === s).length;
  const parts = [
    [n("completed"), "finished"],
    [n("stopped"), "stopped"],
    [n("failed"), "failed"],
  ].filter(([c]) => c) as [number, string][];
  return parts.map(([c, w]) => `${c} ${w}`).join(", ");
}

/** The strip's icon: waiting while one runs, else how the ended ones went (a stopped one is not settled work). */
export function agentsIcon(tasks: TaskDTO[] | null | undefined): "waiting" | "settled" | "failed" | "seen" {
  const g = groupTasks(tasks);
  if (g.running.length) return "waiting";
  if (g.ended.some((t) => t.status === "failed")) return "failed";
  if (g.ended.some((t) => t.status === "stopped")) return "seen";
  return "settled";
}

/** "2 agents · Running build": the running count and the newest running task's activity. */
export function agentsSummary(tasks: TaskDTO[] | null | undefined): string {
  const { running, ended } = groupTasks(helpers(tasks));
  if (!running.length) {
    const n = ended.length;
    if (!n) return "";
    // V0.stop-ends-background: agents a Stop ended never read as finished.
    return ended.every((t) => t.status === "completed") ? `${agentsLabel(n)} finished` : `${agentsLabel(n)}: ${endedLabel(ended)}`;
  }
  const newest = [...running].sort((a, b) => ts(b.updatedAt) - ts(a.updatedAt))[0];
  const label = runningLabel(running);
  return newest.activity ? `${label} · ${newest.activity}` : label;
}

/** The second part of a Working-section row: waiting reads the reason and the newest activity; working adds "· N agents". */
export function workingLine(t: Thread, now?: number): string {
  const running = groupTasks(helpers(t.tasks)).running;
  if (onHold(t)) return holdWhy(t); // V0.hold-and-stopped: the line above the group says who holds it
  if (t.attention.state === "waiting") {
    const stall = stallLine(running, now);
    if (stall) return stall;
    const newest = [...running].sort((a, b) => ts(b.updatedAt) - ts(a.updatedAt))[0];
    const reason = t.attention.reason || runningLabel(running);
    return newest?.activity ? `${reason} · ${newest.activity}` : reason;
  }
  // V0.ci-wait-moves: every row in Moving says why it is there; a run with no activity yet says "Working", a start
  // "Starting" (the host's reason), never the project, which the row's first line already names.
  // V0.owner-words: what the agent says it does, before the one tool call that happens to run.
  const base = t.said || t.activity || t.attention.reason || "Working";
  return running.length ? `${base} · ${runningLabel(running)}` : base;
}

/** The log line for a `task` event. */
export function taskEventText(d: { kind?: string; type?: string; description?: string; status?: string; summary?: string; minutes?: number }): string {
  // V0.foreground-command-quiet: a background command is named a command, never an agent.
  const noun = d.type === "local_bash" ? "Command" : "Agent";
  const what = d.description || noun.toLowerCase();
  if (d.kind === "started") return `${noun} started: ${what}`;
  if (d.kind === "quiet") return `No CPU use for ${d.minutes ?? 0} min while waiting for ${what}. The agent was asked to check.`;
  if (d.kind === "reportLost") return `No report from ${what} after ${d.minutes ?? 0} min: it will not come. The agent was told.`;
  const verb = d.status === "failed" ? "failed" : d.status === "stopped" ? "stopped" : "finished";
  // V0.owner-words: a CLI that ran a command without a name puts the whole command in its report. The line says what became
  // of it; the command is one press away.
  const m = /^Background command "([\s\S]*)" (?:was )?(.*)$/.exec(d.summary ?? "");
  if (m) {
    const how = /exit code \d+/.exec(m[2])?.[0];
    return `${noun} ${verb}${how ? ` (${how})` : ""}${isShell(m[1]) ? "" : `: ${m[1]}`}`;
  }
  return `${noun} ${verb}: ${d.summary || what}`;
}

/** Whether a task's name is a command line, not words: it assigns, pipes, joins commands or starts with a path. */
const isShell = (s: string) => /[|;&$`<>{}]|\w=|\n|^\s*(?:cd |[.~/])/.test(s);

/** SPEC 0.5 V0.21: the live line under a working thread, desktop and phone. */
export function liveLine(t: Thread, now: number): string {
  // V0.143: a process that takes nothing Fyr writes is not "Starting" or "Working".
  if (t.unresponsive) return `Not responding since ${clockTime(t.unresponsive.since)} · ${t.unresponsive.reason}`;
  // V0.153: slow because the host thrashes; Fyr waits, nothing failed.
  if (t.machineWait) return `Waiting for the machine (${t.machineWait.why}) · since ${clockTime(t.machineWait.since)}`;
  const running = groupTasks(helpers(t.tasks)).running;
  return [t.activity || "Working", running.length ? runningLabel(running) : "", relTime(t.runStartedAt, now)].filter(Boolean).join(" · ");
}

/** V0.195: the line above the composer while the turn is over and a background command is what the thread waits for; "" otherwise. */
export function waitLine(t: Thread, now: number): string {
  const running = groupTasks(t.tasks).running;
  const commands = running.filter(isCommand);
  if (t.running || !commands.length) return "";
  const stall = stallLine(running, now);
  if (stall) return stall;
  const started = commands.map((c) => c.startedAt).filter(Boolean).sort()[0];
  return [t.attention.reason || runningLabel(running), relTime(started, now)].filter(Boolean).join(" · ");
}

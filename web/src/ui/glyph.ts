// V0.state-glyphs: what a moving thread does, as one icon. The state icon (icons.tsx) says only Working or Waiting; the
// glyph says thinking, a command, an edit, a timer, CI, subagents. It reads codes the host sends (Thread.activityKind,
// Attention.kind) and never the words of a line, except to read a host from before those codes.
import type { Thread } from "../state/types/thread.ts";

/** A working thread: what its run does now. */
export type WorkGlyph = "thinking" | "command" | "edit" | "read" | "search" | "web" | "agent" | "tool" | "approval" | "starting" | "working";
/** A waiting thread: what it waits for. */
export type WaitGlyph = "timer" | "quota" | "ci" | "merge" | "background" | "agents" | "machine" | "queue" | "frozen" | "handover" | "watch" | "hold" | "waiting";
export type Glyph = WorkGlyph | WaitGlyph;

export const GLYPH_LABEL: Record<Glyph, string> = {
  thinking: "Thinking",
  command: "Running a command",
  edit: "Editing",
  read: "Reading",
  search: "Searching",
  web: "On the web",
  agent: "Starting a subagent",
  tool: "Using a tool",
  approval: "Checking an approval",
  starting: "Starting",
  working: "Working",
  timer: "Waits for a time",
  quota: "Waits for the quota",
  ci: "Waits for CI",
  merge: "Merging",
  background: "Waits for a command",
  agents: "Waits for subagents",
  machine: "Waits for the machine",
  queue: "Queued",
  frozen: "Frozen",
  handover: "Moving to another provider",
  watch: "Waits for a watch",
  hold: "On hold",
  waiting: "Waiting",
};

const WORK = new Set<string>(["thinking", "command", "edit", "read", "search", "web", "agent", "tool", "approval", "starting"]);

/** A host from before activityKind: read the line it wrote (agent/digest.go activityLabel). */
function workFromText(a: string): WorkGlyph {
  if (a === "Thinking") return "thinking";
  if (a === "Starting") return "starting";
  if (a.startsWith("Running ")) return "command";
  if (a.startsWith("Editing ") || a.startsWith("Writing ")) return "edit";
  if (a.startsWith("Searching the web")) return "web";
  if (a.startsWith("Searching ") || a.startsWith("Listing ")) return "search";
  if (a.startsWith("Reading ")) return "read";
  if (a.startsWith("Checking ") && a.endsWith("approval…")) return "approval";
  return "working";
}

function workGlyph(t: Thread): WorkGlyph {
  if (!t.running) return "starting";
  const k = t.activityKind;
  if (k && WORK.has(k)) return k as WorkGlyph;
  return workFromText(t.activity ?? "");
}

function waitGlyph(t: Thread): WaitGlyph {
  const waitsOnTime = !!t.waits?.[0]?.at;
  switch (t.attention.kind) {
    case "quota":
      return "quota";
    case "machine":
      return "machine";
    case "handover":
      return "handover";
    case "gate":
    case "slot":
      return "queue";
    case "frozen":
      return "frozen";
    case "hold":
      return "hold";
    case "tasks":
      // a background command, or subagents: the running task kinds say which
      return t.tasks.some((x) => x.status === "running" && x.type === "local_bash") ? "background" : "agents";
    case "report":
      return "agents";
    case "command":
      return "background";
    case "ci":
      return "ci";
    case "merging":
      return "merge";
    case "watch":
      return waitsOnTime ? "timer" : "watch";
    case undefined:
    case "":
      break;
    default:
      return "waiting";
  }
  // a host from before Attention.kind
  if (t.machineWait) return "machine";
  if (t.quotaAccount) return "quota";
  const r = t.attention.reason ?? "";
  if (r.startsWith("Waiting for CI")) return "ci";
  if (t.tasks.some((x) => x.status === "running")) return t.tasks.some((x) => x.status === "running" && x.type === "local_bash") ? "background" : "agents";
  if (waitsOnTime) return "timer";
  if (t.waits?.length) return "watch";
  return "waiting";
}

/** The glyph of a thread that moves without the owner; null for every other state, which keeps its state icon. `as`
 *  reads the thread as working or waiting whatever its row's state (the status line above the composer). */
export function glyphOf(t: Thread, as?: "working" | "waiting"): Glyph | null {
  const st = as ?? t.attention.state;
  if (st === "working") return t.machineWait ? "machine" : workGlyph(t);
  if (st === "waiting") return waitGlyph(t);
  return null;
}

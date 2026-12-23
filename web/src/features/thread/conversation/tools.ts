// Tool call types, summaries, labels, grouping, and formatting helpers for conversations. Pure.

import { middleTruncate, oneLine } from "../../../ui/format.ts";
import { tildePath } from "../../projects/paths.ts";
import type { FyrEventBlock } from "../../../state/types/events.ts";

export interface ToolCall {
  id: string;
  name: string;
  summary: string;
  isError: boolean;
  done: boolean;
  startedAt: number;
  durationMs: number | null;
  /** the human-readable row label (V0.21): the agent's description, else a sentence */
  label: string;
  /** the agent's own description of the call, when it gave one */
  description: string;
  /** the tool input and the result text, for the details view */
  input: unknown;
  output: string;
  /** subagent messages folded under a Task/Agent tool use */
  subMessages: number;
  /** V0.38: the host cut this output; the event with this seq has it whole */
  cutSeq?: number;
  /** V0.subagent-timeline: what the subagent did, in the order it happened: its texts and runs of its tool calls */
  sub: SubStep[];
}

/** One step of a subagent's timeline: a text it wrote, or tool calls it made one after another. */
export type SubStep = { kind: "text"; text: string } | { kind: "calls"; calls: ToolCall[] };

/** The prompt a Task/Agent call gave its subagent, "" when there is none. */
export function agentPrompt(c: ToolCall): string {
  const p = (c.input as { prompt?: unknown } | null)?.prompt;
  return typeof p === "string" ? p.trim() : "";
}

export function str(v: unknown): string {
  return typeof v === "string" ? v : "";
}

function lines(v: unknown): number {
  return typeof v === "string" && v.length ? v.split("\n").length : 0;
}

/** "+42 −18" for edits, from the tool input. */
function diffStat(name: string, input: unknown): string {
  const i = (input && typeof input === "object" ? input : {}) as Record<string, unknown>;
  let add = 0;
  let del = 0;
  if (name === "Edit") {
    add = lines(i.new_string);
    del = lines(i.old_string);
  } else if (name === "MultiEdit" && Array.isArray(i.edits)) {
    for (const e of i.edits as Record<string, unknown>[]) {
      add += lines(e?.new_string);
      del += lines(e?.old_string);
    }
  } else if (name === "Write") {
    add = lines(i.content);
  } else return "";
  return `+${add} −${del}`;
}

/** A short one-line form of a tool input. */
export function summarizeInput(name: string, input: unknown): string {
  const i = (input && typeof input === "object" ? input : {}) as Record<string, unknown>;
  const stat = diffStat(name, input);
  if (stat && typeof i.file_path === "string") return `${oneLine(i.file_path, 160)} ${stat}`;
  const pick =
    str(i.command) ||
    str(i.file_path) ||
    str(i.path) ||
    str(i.pattern) ||
    str(i.description) ||
    str(i.url) ||
    str(i.query) ||
    str(i.prompt);
  if (pick) return oneLine(pick, 160);
  if (name && Object.keys(i).length === 0) return "";
  try {
    return oneLine(JSON.stringify(i), 160);
  } catch {
    return "";
  }
}

const AGENT_TOOLS = new Set(["Task", "Agent"]);

export type ToolRow = { kind: "call"; call: ToolCall } | { kind: "agents"; calls: ToolCall[] };

/** Consecutive Task/Agent calls in one card read as one row: "3 subagents · explore gestures". */
export function toolRows(calls: ToolCall[]): ToolRow[] {
  const rows: ToolRow[] = [];
  for (const c of calls) {
    const last = rows[rows.length - 1];
    if (AGENT_TOOLS.has(c.name)) {
      if (last?.kind === "agents") last.calls.push(c);
      else rows.push({ kind: "agents", calls: [c] });
    } else rows.push({ kind: "call", call: c });
  }
  return rows;
}

// ---- V0.21: calm tool output ----

/** V0.ask-closes-answer: calls that put a question or a request in front of the owner and wait for the answer. */
export const ASKING_TOOLS = new Set(["mcp__fyr__ask", "AskUserQuestion", "mcp__fyr__run_request"]);

/** Calls whose result has its own card in the log: the call itself never shows (unless it failed). */
const CARD_TOOLS = new Set(["mcp__fyr__view_publish", "mcp__fyr__view_state", "mcp__fyr__view_unchanged", "mcp__fyr__show", "mcp__fyr__effect_request", "mcp__fyr__pr_link", "mcp__fyr__settle_when", "mcp__fyr__ask", "AskUserQuestion"]);
/** Plumbing: tool loading and bookkeeping. Extend here. */
const PLUMBING_TOOLS = new Set(["ToolSearch", "TodoWrite", "TodoRead", "ListMcpResourcesTool", "ReadMcpResourceTool"]);
/** Shell bookkeeping: a Bash call whose whole command is one of these. */
const PLUMBING_COMMANDS = [/^\s*settask\b/];

export function hiddenCall(c: Pick<ToolCall, "name" | "isError" | "input">): boolean {
  if (c.isError) return false; // a failed hidden call is shown
  if (CARD_TOOLS.has(c.name) || PLUMBING_TOOLS.has(c.name)) return true;
  if (c.name === "Bash") {
    const cmd = (c.input as { command?: unknown } | undefined)?.command;
    if (typeof cmd === "string" && PLUMBING_COMMANDS.some((r) => r.test(cmd))) return true;
  }
  return false;
}

/** A tool_result's content as text. */
export function resultText(content: unknown): string {
  if (typeof content === "string") return content;
  if (Array.isArray(content))
    return content
      .map((b) => (b && typeof b === "object" && (b as FyrEventBlock).type === "text" ? str((b as FyrEventBlock).text) : b && typeof b === "object" && (b as FyrEventBlock).type === "image" ? "[image]" : ""))
      .filter(Boolean)
      .join("\n");
  return "";
}

const SERVERS: Record<string, string> = { github: "GitHub", gitlab: "GitLab", playwright: "Playwright", fyr: "", slack: "Slack", linear: "Linear", sentry: "Sentry" };
const BUILTIN: Record<string, string> = { WebSearch: "Web search", WebFetch: "Web fetch", MultiEdit: "Edit", NotebookEdit: "Notebook edit", NotebookRead: "Notebook read", TodoWrite: "Todo list", AskUserQuestion: "Question", BashOutput: "Shell output", KillShell: "Stop shell", KillBash: "Stop shell" };

/** Tool names as words: mcp__fyr__show → Show, mcp__github__get_pr → GitHub get pr, mcp__x__y → X y. */
export function friendlyName(name: string): string {
  const m = /^mcp__([^_]+(?:_[^_]+)*?)__(.+)$/.exec(name);
  if (m) {
    const server = m[1].toLowerCase();
    const words = m[2].replace(/[_-]+/g, " ").trim().toLowerCase();
    const label = server in SERVERS ? SERVERS[server] : m[1].charAt(0).toUpperCase() + m[1].slice(1).replace(/[_-]+/g, " ");
    const text = label ? `${label} ${words}` : words;
    return text.charAt(0).toUpperCase() + text.slice(1);
  }
  return BUILTIN[name] ?? name;
}

type Kind = { key: string; one: string; many: (n: number) => string };
const KINDS: Record<string, Kind> = {
  read: { key: "read", one: "read 1 file", many: (n) => `read ${n} files` },
  edit: { key: "edit", one: "edited 1 file", many: (n) => `edited ${n} files` },
  bash: { key: "bash", one: "ran 1 command", many: (n) => `ran ${n} commands` },
  search: { key: "search", one: "searched the code", many: (n) => `searched the code ${n} times` },
  web: { key: "web", one: "searched the web", many: (n) => `searched the web ${n} times` },
  fetch: { key: "fetch", one: "fetched 1 page", many: (n) => `fetched ${n} pages` },
  agent: { key: "agent", one: "started 1 subagent", many: (n) => `started ${n} subagents` },
};
const KIND_OF: Record<string, string> = { Read: "read", NotebookRead: "read", Edit: "edit", MultiEdit: "edit", Write: "edit", NotebookEdit: "edit", Bash: "bash", BashOutput: "bash", Grep: "search", Glob: "search", LS: "search", WebSearch: "web", WebFetch: "fetch", Task: "agent", Agent: "agent" };

/** V0.owner-words: what the agent did with one of Fyr's own tools, for a line that says what a fold holds. A tool without
 *  words here reads "used Thread rename". */
const FYR_DID: Record<string, string> = {
  ask: "asked you a question",
  change_list: "read the changes",
  change_open: "opened a change",
  change_request: "asked for a merge",
  change_update: "updated a change",
  fyr_state: "read the thread's state",
  goal: "worked on the goal",
  host_setup: "set up the host",
  issue_link: "linked an issue",
  keep_process: "kept a process running",
  offer_action: "offered a next step",
  pr_create: "opened a PR",
  project_learn: "updated the playbook",
  project_setup: "set up the project",
  run_request: "asked you to run a command",
  settle_request: "asked to settle",
  show: "showed you something",
  thread_hold: "changed what is on hold",
  thread_new: "started a thread",
  thread_read: "read another thread",
  thread_rename: "renamed the thread",
  thread_send: "messaged another thread",
  threads: "looked at the threads",
  watch: "set a wait",
};
const fyrDid = (name: string): string | undefined => (name.startsWith("mcp__fyr__") ? FYR_DID[name.slice("mcp__fyr__".length)] : undefined);

/** "Read 3 files · ran 2 commands · searched the web · edited 1 file", in order of first use. */
export function groupSummary(calls: (Pick<ToolCall, "name"> & { description?: string })[]): string {
  const counts = new Map<string, { kind?: Kind; label?: string; described?: string; did?: string; n: number }>();
  for (const c of calls) {
    const k = KIND_OF[c.name];
    const id = k ?? `other:${c.name}`;
    const cur = counts.get(id) ?? (k ? { kind: KINDS[k], n: 0 } : { label: friendlyName(c.name), did: fyrDid(c.name), n: 0 });
    // Commands are named by the agent's first description: "Ran the Go tests and 2 more".
    if (k === "bash" && !cur.described && c.description) cur.described = pastTense(c.description);
    cur.n++;
    counts.set(id, cur);
  }
  const parts = [...counts.values()].map((v) => {
    if (v.described) return lowerFirst(v.n === 1 ? v.described : `${v.described} and ${v.n - 1} more`);
    if (v.did) return v.n === 1 ? v.did : `${v.did} ${v.n} times`;
    return v.kind ? (v.n === 1 ? v.kind.one : v.kind.many(v.n)) : v.n === 1 ? `used ${v.label}` : `used ${v.label} ${v.n} times`;
  });
  const text = parts.join(" · ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

function lowerFirst(s: string): string {
  // Keep proper nouns and acronyms ("Go", "CI") as written after the first word.
  return s.charAt(0).toLowerCase() + s.slice(1);
}

export interface GroupStats {
  failed: number;
  running: number;
  /** #91: the last call failed (a failure earlier in the group that a later call got past is not the outcome) */
  lastFailed: boolean;
  /** wall time from the first start to the last finish, when every call finished */
  durationMs: number | null;
}

export function groupStats(calls: ToolCall[]): GroupStats {
  const failed = calls.filter((c) => c.isError).length;
  const running = calls.filter((c) => !c.done).length;
  const lastFailed = calls.length > 0 && calls[calls.length - 1].isError;
  if (running || !calls.length) return { failed, running, lastFailed, durationMs: null };
  const start = Math.min(...calls.map((c) => c.startedAt));
  const end = Math.max(...calls.map((c) => c.startedAt + (c.durationMs ?? 0)));
  return { failed, running, lastFailed, durationMs: start ? Math.max(0, end - start) : null };
}

/** #91: how a folded group reads. Red only when it ended in a failure; amber when a later call got past one. */
export type GroupTone = "failed" | "recovered" | "running" | "ok";
export function groupTone(st: Pick<GroupStats, "failed" | "running" | "lastFailed">): GroupTone {
  if (st.running) return "running";
  if (st.lastFailed) return "failed";
  return st.failed ? "recovered" : "ok";
}

/** A tool group splits into folded runs of plain calls and the subagent rows, which stay as they are (V0.16). */
export type Segment = { kind: "fold"; calls: ToolCall[] } | { kind: "agents"; calls: ToolCall[] };
export function segments(calls: ToolCall[]): Segment[] {
  const out: Segment[] = [];
  for (const r of toolRows(calls)) {
    const last = out[out.length - 1];
    if (r.kind === "agents") out.push({ kind: "agents", calls: r.calls });
    else if (last?.kind === "fold") last.calls.push(r.call);
    else out.push({ kind: "fold", calls: [r.call] });
  }
  return out;
}

/** V0.26: an opened tool group shows at most this many calls (the last ones) before "+N more tools". */
export const VISIBLE_CALLS = 3;

export type CallView = { kind: "call"; call: ToolCall } | { kind: "more"; count: number; label: string };

/** The rows of an opened group: the last calls and every failed call; the rest behind one "+N more tools" row. */
export function capCalls(calls: ToolCall[], expanded: boolean, max = VISIBLE_CALLS): CallView[] {
  const all = calls.map((call): CallView => ({ kind: "call", call }));
  if (expanded || calls.length <= max) return all;
  const keep = calls.map((c, i) => c.isError || i >= calls.length - max);
  const hidden = keep.filter((k) => !k).length;
  if (!hidden) return all;
  const shown = all.filter((_, i) => keep[i]);
  return [{ kind: "more", count: hidden, label: `+${hidden} more ${hidden === 1 ? "tool" : "tools"}` }, ...shown];
}

const OUTPUT_LINES = 200;
/** Long output is cut at 200 lines behind "Show all". */
export function cutOutput(text: string, max = OUTPUT_LINES): { text: string; hidden: number } {
  const lines = text.split("\n");
  if (lines.length <= max) return { text, hidden: 0 };
  return { text: lines.slice(0, max).join("\n"), hidden: lines.length - max };
}

/** The full input of a call, for the details view: the command for Bash, else readable JSON. */
export function fullInput(name: string, input: unknown): string {
  const i = (input && typeof input === "object" ? input : {}) as Record<string, unknown>;
  if (name === "Bash" && typeof i.command === "string") return i.command;
  try {
    return JSON.stringify(input ?? {}, null, 2);
  } catch {
    return String(input);
  }
}

// ---- V0.21: human-readable labels ----

export function descriptionOf(input: unknown): string {
  const d = (input as { description?: unknown } | undefined)?.description;
  return typeof d === "string" ? oneLine(d, 120) : "";
}

/** A path relative to the thread's folder (or ~ for home), shortened in the middle. */
export function relPath(path: string, cwd: string, max = 40): string {
  let p = path;
  const base = cwd.replace(/\/+$/, "");
  if (base && (p === base || p.startsWith(base + "/"))) p = p.slice(base.length + 1) || ".";
  else p = tildePath(p);
  return middleTruncate(p, max);
}

function short(v: string, max = 40): string {
  return middleTruncate(oneLine(v, 400), max);
}

/** A row label: the agent's description when there is one, else a sentence from the tool and its key input. */
export function callLabel(name: string, input: unknown, cwd: string): string {
  const desc = descriptionOf(input);
  if (desc) return desc;
  const i = (input && typeof input === "object" ? input : {}) as Record<string, unknown>;
  const path = str(i.file_path) || str(i.notebook_path) || str(i.path);
  switch (name) {
    case "Read":
    case "NotebookRead":
      return path ? `Read ${relPath(path, cwd)}` : "Read a file";
    case "Edit":
    case "MultiEdit":
    case "NotebookEdit": {
      const st = diffStat(name, input);
      return `Edited ${path ? relPath(path, cwd) : "a file"}${st ? ` (${st})` : ""}`;
    }
    case "Write":
      return `Wrote ${path ? relPath(path, cwd) : "a file"}`;
    case "Grep":
      return `Searched for "${short(str(i.pattern), 32)}"${path ? ` in ${relPath(path, cwd, 28)}` : ""}`;
    case "Glob":
      return `Found files matching ${short(str(i.pattern), 36)}`;
    case "LS":
      return `Listed ${path ? relPath(path, cwd) : "the folder"}`;
    case "WebSearch":
      return `Searched the web for "${short(str(i.query), 36)}"`;
    case "WebFetch": {
      const u = str(i.url).replace(/^https?:\/\//, "");
      return `Fetched ${u ? middleTruncate(u, 40) : "a page"}`;
    }
    case "Bash": {
      const head = commandHead(str(i.command));
      return head ? `Ran ${head}` : "Ran a command";
    }
    case "Task":
    case "Agent":
      return "Started a subagent";
    case "mcp__fyr__thread_send":
      return str(i.id) ? `Messaged ${str(i.id)}` : "Messaged a thread"; // the id is drawn as the thread's title (HumanizedThreads)
    case "mcp__fyr__thread_hold": {
      const n = i.goal === true ? "the goal's threads" : Array.isArray(i.threads) && i.threads.length ? `${i.threads.length} ${i.threads.length === 1 ? "thread" : "threads"}` : "this thread";
      return i.resume === true ? `Resumed ${n}` : `Put ${n} on hold`;
    }
    case "mcp__fyr__thread_read":
      return str(i.id) ? `Read ${str(i.id)}` : "Read a thread";
    case "mcp__fyr__thread_new":
      return str(i.title) ? `Started thread ${short(str(i.title), 36)}` : "Started a thread";
    case "mcp__fyr__thread_rename":
      return str(i.title) ? `Renamed thread to ${short(str(i.title), 36)}` : "Renamed thread";
    default: {
      const key = str(i.title) || str(i.query) || str(i.url) || path || str(i.name);
      return key ? `${friendlyName(name)} ${short(key, 32)}` : friendlyName(name);
    }
  }
}

/** The first words of a shell command, readable: "yarn test", "go test", "git rebase". */
function commandHead(cmd: string): string {
  const first = cmd.split(/&&|\|\||;|\|/)[0].trim();
  const words = first.split(/\s+/).filter((w) => !/^[A-Z_]+=/.test(w));
  const head: string[] = [];
  for (const w of words) {
    if (head.length >= 2 || w.startsWith("-") || /[/"'$`]/.test(w)) break;
    head.push(w);
  }
  return middleTruncate(head.join(" "), 32);
}

const PAST: Record<string, string> = {
  run: "ran", check: "checked", build: "built", install: "installed", list: "listed", show: "showed", find: "found", get: "got",
  fetch: "fetched", test: "tested", start: "started", stop: "stopped", create: "created", update: "updated", read: "read",
  view: "viewed", verify: "verified", open: "opened", push: "pushed", commit: "committed", rebase: "rebased", deploy: "deployed",
  kill: "killed", wait: "waited", search: "searched", count: "counted", print: "printed", compile: "compiled", format: "formatted",
  lint: "linted", inspect: "inspected", look: "looked", copy: "copied", move: "moved", remove: "removed", delete: "deleted",
  make: "made", write: "wrote", add: "added", clean: "cleaned", restart: "restarted", watch: "watched", take: "took", capture: "captured",
};

/** "Run the Go tests" → "Ran the Go tests"; unknown verbs are kept as written. */
export function pastTense(description: string): string {
  const m = /^(\w+)(.*)$/s.exec(description);
  if (!m) return description;
  const p = PAST[m[1].toLowerCase()];
  return p ? p.charAt(0).toUpperCase() + p.slice(1) + m[2] : description;
}

/** V0.38: the whole output of one call, from the full event the host returns. */
export function fullOutputOf(ev: { data?: unknown }, toolUseId: string): string | null {
  const d = (ev?.data ?? {}) as { message?: { content?: FyrEventBlock[] } };
  for (const b of d.message?.content ?? []) {
    if (b.type === "tool_result" && b.tool_use_id === toolUseId) return resultText(b.content);
  }
  return null;
}

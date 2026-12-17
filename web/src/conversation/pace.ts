// V0.41: pacing. What the owner reads (outcome) at full weight; the work (process) quiet and folded. Pure.

import { failureWait, type Item } from "./fold.ts";
import { groupStats, groupSummary, groupTone, type GroupTone, type ToolCall } from "./tools.ts";

/** outcome: read at full weight; process: quiet; end: the small line that closes a run. */
export type Role = "outcome" | "process" | "end";

export type Entry =
  | { kind: "item"; key: string; item: Item; role: Role }
  | { kind: "fold"; key: string; items: Item[]; text: string; steps: number; failed: number; running: number; tone: GroupTone; durationMs: number | null };

function turnOf(it: Item, users: number): string {
  return it.run !== undefined ? `r${it.run}` : `o${users}`;
}

/**
 * The role of each item. Outcome: the owner's messages, the agent's last message of a run (the
 * newest one while the run goes on), the agent's last message before a mid-run owner message it
 * read (that message closed an answer, V0.midrun-answer), the agent's last message before it asked
 * the owner something (a question or a Run card, V0.ask-closes-answer), previews, and failures (a failed run,
 * effect or agent). Process: everything the agent did on the way there, its earlier messages
 * included.
 */
export function roles(items: Item[]): Role[] {
  const lastText = new Map<string, number>();
  // V0.midrun-answer: texts that answered before the owner's next mid-run message was read.
  const answered = new Set<number>();
  let since = -1; // the newest non-quiet text of the current run since its last read owner message
  let users = 0;
  const turns = items.map((it, i) => {
    if (it.kind === "user" && it.run === undefined) users++;
    const t = turnOf(it, users);
    if (it.kind === "assistant" && !it.quiet) {
      lastText.set(t, i);
      since = i;
    }
    if (it.kind === "run" || (it.kind === "user" && it.run === undefined)) since = -1;
    if (it.kind === "user" && it.run !== undefined && readByAgent(it)) {
      // A message the agent read in the middle of a run sits where it was read; the text just
      // before it answered what came before. It is not judged by its words (decision 0011).
      if (since >= 0 && items[since].run === it.run) answered.add(since);
      since = -1;
    }
    return t;
  });
  return items.map((it, i): Role => {
    switch (it.kind) {
      case "user":
      case "preview":
      case "handover":
      case "runcard": // never folded away: it holds buttons and a result
      case "milestone": // V0.thread-milestones: what happened is never folded into the work
        return "outcome";
      case "assistant":
        return !it.quiet && (lastText.get(turns[i]) === i || answered.has(i) || it.asks) ? "outcome" : "process";
      case "run":
        // V0.quota-wait, V0.overload-retry: a wait is not an outcome the owner acts on.
        return it.failure && !failureWait(it.failure.class) ? "outcome" : "end";
      case "effect":
        return it.ok ? "process" : "outcome";
      case "task":
        return it.status === "failed" ? "outcome" : "process";
      default:
        return "process";
    }
  });
}

/** The owner's message that the agent read: read, sent before messages had ids (""), or found
 *  read through the outbox. Not a cancelled or lost one, and not one from another thread. */
function readByAgent(it: Extract<Item, { kind: "user" }>): boolean {
  return (it.delivery === "read" || it.delivery === "") && (!it.from || it.from === "view");
}

/** The run still going: the newest run with items and no end yet. */
export function liveRun(items: Item[]): number | undefined {
  let max: number | undefined;
  for (const it of items) if (it.run !== undefined && (max === undefined || it.run > max)) max = it.run;
  if (max === undefined) return undefined;
  return items.some((it) => it.kind === "run" && it.run === max) ? undefined : max;
}

/**
 * V0.41: consecutive process items fold into one line ("Read 3 files · ran 2 commands · 2 min"),
 * one tap from every step. The agent's messages never fold (V0.messages-never-fold): an earlier
 * message of a run reads quiet but stays in sight and splits the steps around it. Not folded: a single step, a stretch of system lines only (they are one
 * line each already), the newest stretch of the live run (what is happening now), and everything
 * when tool details are on.
 */
export function pace(items: Item[], opts: { details?: boolean } = {}): Entry[] {
  const rs = roles(items);
  const live = liveRun(items);
  const out: Entry[] = [];
  let stretch: Item[] = [];
  const flush = (atEnd: boolean) => {
    const s = stretch;
    stretch = [];
    if (!s.length) return;
    const work = s.some((it) => it.kind === "tools" || it.kind === "assistant");
    const liveTail = atEnd && live !== undefined && s[s.length - 1].run === live;
    if (opts.details || s.length < 2 || !work || liveTail) {
      for (const it of s) out.push({ kind: "item", key: it.key, item: it, role: "process" });
      return;
    }
    out.push(foldOf(s));
  };
  items.forEach((it, i) => {
    // V0.messages-never-fold: the agent's words to the owner never hide in a fold; an earlier
    // message of a run stays quiet (process) but in sight, and the tools on either side fold apart.
    if (rs[i] === "process" && !(it.kind === "assistant" && !it.quiet)) {
      stretch.push(it);
      return;
    }
    flush(false);
    out.push({ kind: "item", key: it.key, item: it, role: rs[i] });
  });
  flush(true);
  return out;
}

/** V0.midrun-answer: a fold that holds the agent's text says so first ("1 message · Ran 5
 *  commands"). Since V0.messages-never-fold only a quiet text (V0.37) can be in a fold. */
function foldText(s: Item[], calls: ToolCall[], steps: number): string {
  const msgs = s.filter((it) => it.kind === "assistant").length;
  const said = msgs ? `${msgs} ${msgs === 1 ? "message" : "messages"}` : "";
  const rest = calls.length ? groupSummary(calls) : steps > msgs ? `${steps - msgs} steps` : "";
  return [said, rest].filter(Boolean).join(" · ");
}

function foldOf(s: Item[]): Extract<Entry, { kind: "fold" }> {
  const calls = s.flatMap((it) => (it.kind === "tools" ? it.calls : []));
  const steps = calls.length + s.filter((it) => it.kind !== "tools").length;
  let start = Infinity;
  let end = 0;
  for (const it of s) {
    if (it.at) {
      start = Math.min(start, it.at);
      end = Math.max(end, it.at);
    }
    if (it.kind === "tools")
      for (const c of it.calls) {
        if (c.startedAt) start = Math.min(start, c.startedAt);
        end = Math.max(end, c.startedAt + (c.durationMs ?? 0));
      }
  }
  const st = groupStats(calls);
  return {
    kind: "fold",
    key: `${s[0].key}.fold`,
    items: s,
    text: foldText(s, calls, steps),
    steps,
    failed: st.failed,
    running: st.running,
    tone: groupTone(st),
    durationMs: start !== Infinity && end >= start && !st.running ? end - start : null,
  };
}

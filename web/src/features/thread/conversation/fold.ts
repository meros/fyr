// Immutable copy-on-write fold from the typed event timeline into render Items. Pure.

import { failureLine, isProviderWait } from "../failure-words.ts";
import { firstLine, span } from "../../../ui/format.ts";
import type { HostId } from "../../../state/hostid.ts";
import { actionEventLine, changeEventLine } from "../offers.ts";
import type { Failure, Reads } from "../../../state/types/thread.ts";
import type { FyrEvent, FyrEventBlock, KnownFyrEvent } from "../../../state/types/events.ts";
import { taskEventText } from "../tasks.ts";
import { changeOf, choices, fact, goalActed, mergeAsked, mergeResult, type Milestone } from "../../changes/milestones.ts";
import { toldLine } from "../../hosts/undeclared.ts";
import { previewCard, type PreviewCard } from "../previews.ts";
import type { ContentUrls } from "../attach.ts";
import { ASKING_TOOLS, callLabel, descriptionOf, hiddenCall, resultText, str, summarizeInput, type ToolCall } from "./tools.ts";

/** SPEC 0.5 V0.33: where a message is on its way to the agent; "" for messages from before tracking. */
export type Delivery = "" | "sent" | "queued" | "accepted" | "read" | "cancelled" | "lost" | "held";

/** V0.41: when the event arrived and which run it belongs to (undefined outside a run). */
export interface ItemMeta {
  at?: number;
  run?: number;
}

export type Item = (
  | {
      kind: "user";
      key: string;
      text: string;
      images: number;
      from?: string;
      attachments: { id: string; name: string; mediaType: string; size: number }[];
      /** the message id (V0.33) */
      id?: string;
      delivery: Delivery;
      /** not read yet: it renders after "Agent is here" */
      pending: boolean;
      /** the owner's last message the agent read: the only one that says "Read" */
      lastRead: boolean;
    }
  /** asks: V0.ask-closes-answer, the agent asked the owner something right after this text */
  | { kind: "assistant"; key: string; text: string; quiet?: boolean; asks?: boolean }
  | { kind: "tools"; key: string; calls: ToolCall[] }
  | { kind: "run"; key: string; failure: Failure | null; interrupted: boolean; durationMs?: number; compact: boolean }
  | { kind: "effect"; key: string; action: string; ok: boolean; text: string; line: string }
  /** V0.run-cards-in-conversation: the agent asked the owner to run this request here; its Run card stands at this place */
  | { kind: "runcard"; key: string; action: string }
  | { kind: "note"; key: string; text: string; line: string }
  /** V0.164 (N9): what Fyr told the agent about heavy work it did not ask for; `text` is the whole notice */
  | { kind: "undeclared"; key: string; text: string; line: string }
  | { kind: "answer"; key: string; text: string; cancelled?: boolean }
  /** V0.thread-milestones: what happened to the work (merged, a merge asked, the owner's choice, a stage reached); always in sight */
  | ({ kind: "milestone"; key: string } & Milestone)
  | { kind: "preview"; key: string; card: PreviewCard }
  | { kind: "task"; key: string; text: string; /** the task's own words, one press away */ full?: string; status: string; started: boolean }
  /** V0.45, V0.trans-host-handover: the thread moved to another profile or host */
  | {
      kind: "handover";
      key: string;
      from: string;
      to: string;
      rung: string;
      note?: string;
      atIso: string;
      fromHost?: string;
      fromHostId?: string;
      fromThread?: string;
      toHost?: string;
      toHostId?: string;
      toThread?: string;
      /** Decision 0046 §5: automatic mid-thread quota fallback metadata */
      auto?: boolean;
      reason?: string;
      until?: string;
    }
) &
  ItemMeta;

export interface BuildOptions {
  /** V0.33: ids of the messages the host still holds; others are not waiting, whatever events arrived */
  outbox?: string[];
  /** "Show tool details": every machine line in full (V0.21) */
  details?: boolean;
  /** the thread's folder, for relative paths in labels */
  cwd?: string;
  /** V0.54: the thread's host, which serves its previews */
  host?: HostId;
  /** #41: where previews load from (the Api's); the host's paths when absent */
  urls?: ContentUrls;
}

/** V0.subagent-timeline: the tool call with this id anywhere in the items, also inside a subagent's steps. */
export function findCall(items: Item[], id: string): ToolCall | undefined {
  const inCalls = (calls: ToolCall[]): ToolCall | undefined => {
    for (const c of calls) {
      if (c.id === id) return c;
      for (const s of c.sub) {
        const f = s.kind === "calls" ? inCalls(s.calls) : undefined;
        if (f) return f;
      }
    }
    return undefined;
  };
  for (const it of items) {
    const f = it.kind === "tools" ? inCalls(it.calls) : undefined;
    if (f) return f;
  }
  return undefined;
}

const KNOWN_EVENT_TYPES = new Set<string>([
  "run.started",
  "user",
  "message.state",
  "msg",
  "view.forced",
  "run.ended",
  "preview",
  "task",
  "effect.result",
  "tool.refused",
  "agent.unresponsive",
  "agent.restarted",
  "goal.settled",
  "goal.restarted",
  "session.gone",
  "change",
  "run.requested",
  "action",
  "handover",
  "effect.error",
  "slot",
  "decision.opened",
  "milestone",
  "decision.closed",
  "decision.autoApproved",
]);

function asKnownEvent(e: FyrEvent): KnownFyrEvent | null {
  if (!KNOWN_EVENT_TYPES.has(e.type)) return null;
  if (e.data !== undefined && e.data !== null && typeof e.data !== "object") return null;
  return e as KnownFyrEvent;
}

function blocksOf(data: unknown): FyrEventBlock[] {
  const c = (data as { message?: { content?: unknown } } | null | undefined)?.message?.content;
  if (Array.isArray(c)) return c as FyrEventBlock[];
  if (typeof c === "string") return [{ type: "text", text: c }];
  return [];
}

/** A user message's attachment records, as the host logged them: those without an id are dropped. */
function attachmentsOf(v: unknown): { id: string; name: string; mediaType: string; size: number }[] {
  if (!Array.isArray(v)) return [];
  return v.flatMap((a: Record<string, unknown> | null) => (a && typeof a.id === "string" ? [{ id: a.id, name: str(a.name) || "file", mediaType: str(a.mediaType), size: Number(a.size) || 0 }] : []));
}

/** The thread's preview cards, in log order (for the filmstrip). */
export function previewsOf(events: FyrEvent[], host?: HostId, urls?: ContentUrls): PreviewCard[] {
  const out: PreviewCard[] = [];
  for (const e of events) {
    if (e.type !== "preview") continue;
    const c = previewCard(e.seq, e.at, e.data, host, urls);
    if (c) out.push(c);
  }
  return out;
}

type ToolsItem = Extract<Item, { kind: "tools" }>;

type CallLoc =
  | { kind: "root"; itemIndex: number; callIndex: number }
  | { kind: "sub"; parentId: string; subIndex: number; callIndex: number };

function finishCall(c: ToolCall, b: FyrEventBlock, at: number, cutSeq?: number): ToolCall {
  return {
    ...c,
    ...(cutSeq ? { cutSeq } : {}),
    done: true,
    isError: !!b.is_error,
    output: resultText(b.content),
    durationMs: c.startedAt && at ? Math.max(0, at - c.startedAt) : null,
  };
}

/** V0.event-store: the conversation as an immutable copy-on-write fold over the timeline. `feed` takes the next events,
 *  oldest first, and `items` answers the conversation so far; feeding a timeline in parts gives what feeding it whole
 *  gives. Previously emitted Item and ToolCall objects are never mutated in place, preserving structural sharing and
 *  referential integrity for memoized components. */
export function conversationBuilder(opts: Omit<BuildOptions, "outbox"> = {}): { feed(events: readonly FyrEvent[]): void; items(outbox?: string[]): Item[] } {
  const details = !!opts.details;
  const cwd = opts.cwd ?? "";
  const items: Item[] = [];
  // V0.37: inside the turn Fyr forced to update the live view, the agent's text is one quiet line.
  let forcedTurn = false;
  // Index of every ToolCall (top-level or nested in subagents) so updates clone only the affected path.
  const callLoc = new Map<string, CallLoc>();
  // V0.33: a message with an id waits here until the agent reads it (or it is
  // cancelled or lost); it then takes its place in the log at that point.
  const held = new Map<string, Extract<Item, { kind: "user" }>>();
  // where each held message was sent: its place if its read event never arrives (V0.33)
  const heldAt = new Map<string, { index: number; meta: ItemMeta }>();
  let groupIndex = -1;
  // V0.41: runs are numbered from 1; `inRun` is false between run.ended and the next run.started.
  let run = 0;
  let inRun = false;
  let now = 0;
  const meta = (): ItemMeta => (inRun ? { at: now, run } : { at: now });
  // V0.ask-closes-answer: the agent's newest text of this run since the owner's last message; a question closes it.
  let said = -1;
  // V0.thread-milestones: merge asks already shown (an ask opens again after CI reruns), the heads Fyr approved
  // itself (auto-merge), and the changes whose merge has its line (the host's "merged" fact would repeat it).
  const askedMerge = new Set<string>();
  const autoHeads = new Set<string>();
  const mergedChanges = new Set<string>();
  // Preserve calmed ToolsItem object identity across `items()` calls while the underlying ToolsItem is unchanged.
  const calmedCache = new WeakMap<ToolsItem, ToolsItem | null>();

  const pushItem = (it: Item) => {
    groupIndex = -1;
    if (it.kind === "user") said = -1;
    else if (it.kind === "assistant" && !it.quiet) said = items.length;
    // a held message keeps the time it was sent; it joins the run that read it
    items.push({ ...meta(), ...it, ...(inRun ? { run } : {}) });
  };

  const newCall = (b: FyrEventBlock, at: number): ToolCall => ({
    id: b.id ?? "",
    name: b.name ?? "tool",
    summary: summarizeInput(b.name ?? "", b.input),
    label: callLabel(b.name ?? "", b.input, cwd),
    description: descriptionOf(b.input),
    input: b.input,
    output: "",
    isError: false,
    done: false,
    startedAt: at,
    durationMs: null,
    subMessages: 0,
    sub: [],
  });

  const updateCall = (id: string, transform: (c: ToolCall) => ToolCall): void => {
    const loc = callLoc.get(id);
    if (!loc) return;
    if (loc.kind === "root") {
      const item = items[loc.itemIndex] as ToolsItem;
      const prev = item.calls[loc.callIndex];
      const next = transform(prev);
      if (next === prev) return;
      const nextCalls = item.calls.slice();
      nextCalls[loc.callIndex] = next;
      items[loc.itemIndex] = { ...item, calls: nextCalls };
      return;
    }
    updateCall(loc.parentId, (parent) => {
      const step = parent.sub[loc.subIndex];
      if (!step || step.kind !== "calls") return parent;
      const prev = step.calls[loc.callIndex];
      const next = transform(prev);
      if (next === prev) return parent;
      const nextCalls = step.calls.slice();
      nextCalls[loc.callIndex] = next;
      const nextSub = parent.sub.slice();
      nextSub[loc.subIndex] = { kind: "calls", calls: nextCalls };
      return { ...parent, sub: nextSub };
    });
  };

  const feed = (events: readonly FyrEvent[]) => {
    for (const raw of events) {
      const at = Date.parse(raw.at) || 0;
      now = at;
      const key = String(raw.seq);
      const e = asKnownEvent(raw);
      if (!e) continue;
      switch (e.type) {
        case "run.started":
          run++;
          inRun = true;
          said = -1;
          break;
        case "user": {
          const text = str(e.data?.text);
          // Fyr's own messages to the agent are system notes, not the user's words: hidden unless details are on.
          if (/^\[Fyr\]/.test(text)) {
            if (details) pushItem({ kind: "note", key, text, line: firstLine(text.replace(/^\[Fyr\]\s*/, ""), 100) });
            break;
          }
          const id = str(e.data?.id);
          const from = str(e.data?.from);
          const it: Extract<Item, { kind: "user" }> = {
            kind: "user",
            key,
            text: str(e.data?.text),
            images: Number(e.data?.images) || 0,
            from: from || undefined,
            attachments: attachmentsOf(e.data?.attachments),
            id: id || undefined,
            // V0.quota-account-out: kept for the account's reset; the send at the reset writes it again, as sent
            delivery: id ? (e.data?.held ? "held" : "sent") : "",
            pending: false,
            lastRead: false,
          };
          if (id) {
            held.set(id, it);
            heldAt.set(id, { index: items.length, meta: meta() });
          } else pushItem(it);
          break;
        }
        case "message.state": {
          const it = held.get(str(e.data?.id));
          const st = str(e.data?.state);
          if (!it) break;
          if (st === "queued" || st === "accepted") {
            held.set(it.id!, { ...it, delivery: st });
          } else if (st === "read" || st === "cancelled" || st === "lost") {
            held.delete(it.id!);
            pushItem({ ...it, delivery: st });
          }
          break;
        }
        case "msg": {
          const d = e.data ?? {};
          const parent: string | null = d.parent_tool_use_id ?? null;
          const blocks = blocksOf(d);
          if (parent) {
            if (!callLoc.has(parent)) break;
            const added: { id: string; subIndex: number; callIndex: number }[] = [];
            const finished: { id: string; block: FyrEventBlock }[] = [];
            updateCall(parent, (host) => {
              let sub = host.sub;
              for (const b of blocks) {
                if (b.type === "tool_use") {
                  const c = newCall(b, at);
                  const lastIdx = sub.length - 1;
                  const last = sub[lastIdx];
                  if (last?.kind === "calls") {
                    const nextCalls = [...last.calls, c];
                    sub = [...sub.slice(0, lastIdx), { kind: "calls", calls: nextCalls }];
                    added.push({ id: c.id, subIndex: lastIdx, callIndex: nextCalls.length - 1 });
                  } else {
                    const nextSubIdx = sub.length;
                    sub = [...sub, { kind: "calls", calls: [c] }];
                    added.push({ id: c.id, subIndex: nextSubIdx, callIndex: 0 });
                  }
                } else if (b.type === "tool_result") {
                  finished.push({ id: b.tool_use_id ?? "", block: b });
                } else if (b.type === "text" && d.type === "assistant" && b.text?.trim()) {
                  sub = [...sub, { kind: "text", text: b.text }];
                }
              }
              return { ...host, subMessages: host.subMessages + 1, sub };
            });
            for (const loc of added) {
              callLoc.set(loc.id, { kind: "sub", parentId: parent, subIndex: loc.subIndex, callIndex: loc.callIndex });
            }
            for (const { id, block } of finished) {
              updateCall(id, (c) => finishCall(c, block, at, d.cut ? e.seq : undefined));
            }
            break;
          }
          for (const b of blocks) {
            if (d.type === "assistant" && b.type === "text") {
              if (b.text?.trim()) pushItem({ kind: "assistant", key: `${key}.${items.length}`, text: b.text, ...(forcedTurn ? { quiet: true } : {}) });
            } else if (d.type === "assistant" && b.type === "tool_use") {
              if (ASKING_TOOLS.has(b.name ?? "") && said >= 0) {
                items[said] = { ...(items[said] as Extract<Item, { kind: "assistant" }>), asks: true };
                said = -1;
              }
              const c = newCall(b, at);
              if (groupIndex < 0) {
                groupIndex = items.length;
                items.push({ kind: "tools", key: `${key}.${items.length}`, calls: [c], ...meta() });
                callLoc.set(c.id, { kind: "root", itemIndex: groupIndex, callIndex: 0 });
              } else {
                const prev = items[groupIndex] as ToolsItem;
                const nextCalls = [...prev.calls, c];
                items[groupIndex] = { ...prev, calls: nextCalls };
                callLoc.set(c.id, { kind: "root", itemIndex: groupIndex, callIndex: nextCalls.length - 1 });
              }
            } else if (b.type === "tool_result") {
              updateCall(b.tool_use_id ?? "", (c) => finishCall(c, b, at, d.cut ? e.seq : undefined));
            }
            // thinking and image blocks are not shown in v0
          }
          break;
        }
        case "view.forced":
          forcedTurn = true;
          break;
        case "run.ended": {
          forcedTurn = false;
          const d = e.data ?? {};
          pushItem({
            kind: "run",
            key,
            failure: d.failure ?? null,
            interrupted: !!d.interrupted,
            durationMs: typeof d.durationMs === "number" ? d.durationMs : undefined,
            compact: !details,
          });
          inRun = false;
          said = -1;
          break;
        }
        case "preview": {
          const card = previewCard(e.seq, e.at, e.data, opts.host, opts.urls);
          if (card) pushItem({ kind: "preview", key, card });
          break;
        }
        case "task": {
          // The Agents strip carries starts and finishes; only a failed agent gets a line by default, and V0.195's quiet wait.
          const failed = e.data?.kind === "ended" && e.data?.status === "failed";
          if (details || failed || e.data?.kind === "quiet") pushItem({ kind: "task", key, text: taskEventText(e.data ?? {}), ...(failed && str(e.data?.summary) ? { full: str(e.data?.summary) } : {}), status: str(e.data?.status), started: e.data?.kind === "started" });
          break;
        }
        case "effect.result": {
          if (e.data?.action === "pr.merge") {
            const args = (e.data?.args ?? {}) as Record<string, unknown>;
            const m = mergeResult(e.data, autoHeads.has(str(args.head)));
            if (e.data?.ok && changeOf(args)) mergedChanges.add(changeOf(args));
            pushItem({ kind: "milestone", key, ...m });
            break;
          }
          const text = str(e.data?.text);
          pushItem({ kind: "effect", key, action: str(e.data?.action), ok: !!e.data?.ok, text, line: firstLine(text, 100) || `${str(e.data?.action) || "Action"}: ${e.data?.ok ? "done" : "failed"}` });
          break;
        }
        case "tool.refused": {
          // V0.133: the agent CLI refused a tool call without asking Fyr (its
          // input was closed); one failed line, so "stopped at your request"
          // is not read as the owner's doing.
          const tool = str(e.data?.tool) || "A tool call";
          const why = str(e.data?.why) || "The agent CLI refused it without asking Fyr; not the owner.";
          pushItem({ kind: "effect", key, action: "refused", ok: false, text: why, line: `${tool} was refused without asking you` });
          break;
        }
        case "agent.unresponsive": {
          // V0.143: the agent process took nothing Fyr wrote; one failed line with the reason.
          const reason = str(e.data?.reason) || "it took nothing Fyr wrote";
          pushItem({ kind: "effect", key, action: "unresponsive", ok: false, text: reason, line: `The agent stopped responding: ${reason}` });
          break;
        }
        case "agent.restarted": {
          // V0.143: Fyr ended the process and resumed the session; it names the background tasks that ended with it.
          const why = str(e.data?.why);
          const tasks = Array.isArray(e.data?.tasks) ? e.data.tasks.map(String) : [];
          const text = [why && `Why: ${why}.`, tasks.length ? `Background tasks ended: ${tasks.join(", ")}.` : "", "The unread messages go to the new process."].filter(Boolean).join("\n");
          pushItem({ kind: "effect", key, action: "restarted", ok: true, text, line: tasks.length ? `Agent restarted; ended ${tasks.join(", ")}` : "Agent restarted" });
          break;
        }
        case "goal.settled":
        case "goal.restarted":
          pushItem({ kind: "milestone", key, ...goalActed(e.type, e.data) });
          break;
        case "session.gone": {
          // V0.session-gone: the CLI no longer had the session; Fyr started a fresh one that reads the conversation.
          const path = str(e.data?.path);
          const text = [str(e.data?.note), path ? `The new session reads the conversation from ${path}.` : "Fyr could not write the conversation for it."].filter(Boolean).join("\n");
          pushItem({ kind: "effect", key, action: "session gone", ok: true, text, line: "The agent's session was gone; Fyr started a fresh one" });
          break;
        }
        case "change": {
          // V0.59: a change tool call, one line; the Changes tab holds the record.
          const line = changeEventLine(e.data);
          pushItem({ kind: "effect", key, action: "change", ok: true, text: line, line });
          break;
        }
        case "run.requested":
          pushItem({ kind: "runcard", key, action: str(e.data?.action) });
          break;
        case "action": {
          // V0.60: a press and its result; the output is the text.
          const a = actionEventLine(e.data);
          pushItem({ kind: "effect", key, action: "action", ok: a.ok, text: str(e.data?.output) || a.line, line: a.line });
          break;
        }
        case "handover":
          pushItem({
            kind: "handover",
            key,
            from: str(e.data?.from),
            to: str(e.data?.to),
            rung: str(e.data?.rung),
            atIso: e.at,
            ...(str(e.data?.note) ? { note: str(e.data?.note) } : {}),
            ...(str(e.data?.fromHost) ? { fromHost: str(e.data?.fromHost) } : {}),
            ...(str(e.data?.fromHostId) ? { fromHostId: str(e.data?.fromHostId) } : {}),
            ...(str(e.data?.fromThread) ? { fromThread: str(e.data?.fromThread) } : {}),
            ...(str(e.data?.toHost) ? { toHost: str(e.data?.toHost) } : {}),
            ...(str(e.data?.toHostId) ? { toHostId: str(e.data?.toHostId) } : {}),
            ...(str(e.data?.toThread) ? { toThread: str(e.data?.toThread) } : {}),
            ...(e.data?.auto === true ? { auto: true } : {}),
            ...(str(e.data?.reason) ? { reason: str(e.data?.reason) } : {}),
            ...(str(e.data?.until) ? { until: str(e.data?.until) } : {}),
          });
          break;
        case "effect.error": {
          // V0.45: a handover that could not start; other effect errors stay for tool details.
          const err = str(e.data?.error);
          if (e.data?.kind === "handover") pushItem({ kind: "effect", key, action: "handover", ok: false, text: err, line: `Handover failed: ${firstLine(err, 100)}` });
          // V0.108: a title call that failed; the host's line says the title stays.
          if (e.data?.kind === "title") pushItem({ kind: "effect", key, action: "title", ok: false, text: err, line: firstLine(err, 100) });
          // V0.111: a deploy ask that Fyr did not approve by itself, or that waits for another deploy.
          if (e.data?.kind === "autoDeploy") pushItem({ kind: "effect", key, action: "autoDeploy", ok: false, text: err, line: firstLine(err, 100) });
          break;
        }
        case "slot":
          // V0.164: the notice about undeclared heavy work; the other slot events stay out of the log.
          if (str(e.data?.undeclared)) pushItem({ kind: "undeclared", key, text: str(e.data?.undeclared), line: toldLine(e.data ?? {}) });
          // V0.176: Fyr ended the thread's leftover processes.
          if (str(e.data?.leftovers)) pushItem({ kind: "note", key, text: str(e.data?.leftovers), line: str(e.data?.leftovers).replace(/^Fyr /, "") }); // shown as "Fyr: ended …"
          break;
        case "decision.opened": {
          // V0.thread-milestones: a merge ask the owner sees, once per ask.
          const id = str(e.data?.decision?.id);
          const m = mergeAsked(e.data);
          if (m && !askedMerge.has(id)) {
            askedMerge.add(id);
            pushItem({ kind: "milestone", key, ...m });
          }
          break;
        }
        case "milestone": {
          // V0.thread-milestones: a fact Fyr told the agent; a merge that has its own line is not said twice.
          if (e.data?.phase === "merged" && mergedChanges.has(str(e.data?.change))) break;
          if (str(e.data?.text)) pushItem({ kind: "milestone", key, ...fact(e.data) });
          break;
        }
        case "decision.closed": {
          const d = e.data ?? {};
          const answer = str(d.answer);
          // V0.ask-cancel: a card the owner closed without an answer is its own line, not an answer.
          if (d.cancelled === true) pushItem({ kind: "answer", key, text: answer, cancelled: true });
          // V0.thread-milestones: the owner's choice on a question card.
          else if (d.asked === true) pushItem({ kind: "milestone", key, ...choices(answer) });
          else if (d.auto === true) {
            const head = str(d.args?.head);
            if (head) autoHeads.add(head);
            // V0.owner-words: the commit is one press away, not on the line.
            pushItem({ kind: "milestone", key, line: firstLine(answer.replace(/ \(head [0-9a-f]+\)/, ""), 100), tone: "ok", full: answer });
          }
          // Fyr's own closes are not answers: a merge ask held back (V0.136), one that no longer applies.
          else if (d.gate === true) pushItem({ kind: "note", key, text: answer, line: `merge ask not shown yet: ${firstLine(str(d.reason), 90)}` });
          else if (d.void === true) {
            if (d.done !== true) pushItem({ kind: "note", key, text: answer, line: `dropped an ask: ${firstLine(str(d.reason), 90)}` });
          } else if (d.replaced || answer === "withdrawn") break;
          else if (answer) pushItem({ kind: "answer", key, text: answer });
          break;
        }
        case "decision.autoApproved": {
          // V0.tool-approval-judge: quiet audit record folded with process work (V0.41).
          const tool = str(e.data?.tool);
          const summary = str(e.data?.summary);
          const reason = str(e.data?.reason);
          const model = str(e.data?.model);
          const what = summary && summary !== tool ? `${tool} (${summary})` : tool || "tool call";
          const line = reason ? `Auto-approved ${what} — ${reason}` : `Auto-approved ${what}`;
          const text = model ? `${line} [${model}]` : line;
          pushItem({ kind: "note", key, text, line });
          break;
        }
      }
    }
  };

  const calmTools = (list: Item[]): Item[] => {
    const out: Item[] = [];
    for (const it of list) {
      if (it.kind !== "tools") {
        out.push(it);
        continue;
      }
      if (calmedCache.has(it)) {
        const cached = calmedCache.get(it);
        if (cached) out.push(cached);
        continue;
      }
      const calls = it.calls.filter((c) => !hiddenCall(c));
      const calmed: ToolsItem | null = !calls.length ? null : calls.length === it.calls.length ? it : { ...it, calls };
      calmedCache.set(it, calmed);
      if (calmed) out.push(calmed);
    }
    return out;
  };

  const result = (outbox?: string[]): Item[] => {
    const out0 = items.slice();
    const waiting = new Map(held);
    // The host's outbox is the truth: a held message it no longer holds was read (its read event may
    // never have reached this device). It goes back where it was sent, not to the end (found live).
    const holds = outbox ? new Set(outbox) : null;
    if (holds) {
      const back = [...waiting.values()].filter((it) => !holds.has(it.id!)).map((it) => ({ it, at: heldAt.get(it.id!)! }));
      for (const { it, at } of back.sort((a, b) => b.at.index - a.at.index)) {
        out0.splice(at.index, 0, { ...at.meta, ...it, delivery: "read", pending: false });
        waiting.delete(it.id!);
      }
    }
    const out = calmTools(out0);
    let last = -1;
    out.forEach((it, i) => {
      if (it.kind === "user" && it.delivery === "read" && !it.from) last = i;
    });
    if (last >= 0) out[last] = { ...(out[last] as Extract<Item, { kind: "user" }>), lastRead: true };
    for (const it of waiting.values()) out.push({ ...it, pending: true });
    return out;
  };
  return { feed, items: result };
}

/** The conversation of a whole timeline. */
export function buildConversation(events: FyrEvent[], opts: BuildOptions = {}): Item[] {
  const b = conversationBuilder(opts);
  b.feed(events);
  return b.items(opts.outbox);
}

/** V0.event-store: a builder kept across renders. A timeline that only grew at its end (every event before is the
 *  same object, as `mergeSeq` keeps them) feeds only the new events; any other change, or other options, builds
 *  again from the start. */
export function conversationCache(): (events: readonly FyrEvent[], opts?: BuildOptions) => Item[] {
  let b: ReturnType<typeof conversationBuilder> | null = null;
  let fed: readonly FyrEvent[] = [];
  let was: BuildOptions = {};
  return (events, opts = {}) => {
    const same = b && opts.details === was.details && opts.cwd === was.cwd && opts.host === was.host && opts.urls === was.urls;
    if (!b || !same || !grewFrom(fed, events)) {
      b = conversationBuilder(opts);
      fed = [];
    }
    b.feed(events.slice(fed.length));
    fed = events;
    was = opts;
    return b.items(opts.outbox);
  };
}

/** `next` is `prev` with events added at its end. */
function grewFrom(prev: readonly FyrEvent[], next: readonly FyrEvent[]): boolean {
  if (next.length < prev.length) return false;
  for (let i = 0; i < prev.length; i++) if (prev[i] !== next[i]) return false;
  return true;
}

/** V0.33: the quiet word under a message: Waiting, Next step, Sent, Read (the last read one only), Cancelled, Not delivered.
 *  Decision 0048: reads is when the thread's session takes a message sent during a turn; a CLI that reads it only
 *  once the turn ended says so, so the same Waiting does not promise the next step on every CLI. */
export function deliveryLabel(it: Extract<Item, { kind: "user" }>, reads?: Reads): string {
  switch (it.delivery) {
    case "queued":
      return reads === "turn" ? "Waiting for the turn to end" : "Waiting";
    case "accepted":
      return "Next step";
    case "held":
      return "Kept for the quota reset";
    case "sent":
      return "Sent";
    case "read":
      return it.lastRead ? "Read" : "";
    case "cancelled":
      return "Cancelled";
    case "lost":
      return "Not delivered";
  }
  return "";
}

/** V0.quota-wait, V0.overload-retry: the words of a failure that is a wait, not the owner's move: the provider's quota
 *  is out until its reset, or the provider failed in passing (overloaded, a 5xx) and Fyr retries by itself. undefined
 *  for a failure that is the owner's. */
export function failureWait(cls: string | undefined): boolean {
  return isProviderWait(cls);
}

/** SPEC 0.5 V0.21: the words for the end of a run, and what one tap adds (a failure's duration).
 *  V0.quota-in-thread: no cost. The providers are subscriptions; the CLI's dollar figure is what the API would charge.
 *  V0.quota-wait: a run the provider's quota stopped waits for the reset; it did not break.
 *  V0.runs-fold: "Worked", not "Finished": the line is about the turn, and the thread's state says if it is done.
 *  V0.error-voice: a failure reads by its class, never the provider's words. */
export function runLabel(it: Extract<Item, { kind: "run" }>): { text: string; more: string } {
  const d = it.durationMs !== undefined ? span(it.durationMs) : "";
  // V0.error-voice: one line in Fyr's voice; the provider's text is behind Details (failureDetails).
  if (it.failure) return { text: failureLine(it.failure), more: d };
  const text = it.interrupted ? (d ? `Stopped after ${d}` : "Stopped") : d ? `Worked ${d}` : "Turn ended";
  return { text, more: "" };
}

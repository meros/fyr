// Pure status + scheduled-rule model for ComposerStatusBar (Decision 0049 Pillar 1.2).
// Merges AgentStatus, WaitsStrip, and active ScheduledRule items (armed watches, scheduled wakes,
// quota-reset wakes, settleWhenDone) without brittle string-prefix deduplication.
import { failureDetails, isProviderWait } from "./failure-words.ts";
import { clockAt, clockTime, dayMonth } from "../../ui/format.ts";
import { accountOutUntil } from "./handover.ts";
import { settleLine } from "./offers.ts";
import { canSnoozeWait } from "../snooze-quiet/snooze.ts";
import { unavailableReason } from "../../state/store.ts";
import { liveLine, waitLine } from "./tasks.ts";
import type { Thread, WakeUp } from "../../state/types/thread.ts";

export type ScheduledRule =
  | {
      kind: "watch";
      rule: string;
      text: string;
      at?: string;
      canSnooze: boolean;
    }
  | {
      kind: "wake";
      rule: string;
      text: string;
      title: string;
      at: string;
      canSnooze: boolean;
    }
  | {
      kind: "settle";
      rule: string;
      text: string;
      canCancel: boolean;
      cancelDisabled?: string;
    };

export type PrimaryComposerStatus =
  | { kind: "stuck"; line: string; reason: string }
  | { kind: "working"; line: string }
  | { kind: "bg-wait"; line: string; quiet: boolean }
  | { kind: "wait"; line: string; quota: boolean; rawDetails: string };

function formatWakeItem(w: WakeUp, now: number): { text: string; title: string } {
  const at = new Date(Date.parse(w.at));
  const valid = !Number.isNaN(at.getTime());
  const n = new Date(now);
  const hm = valid ? clockTime(w.at) : "";
  const today = valid && at.getFullYear() === n.getFullYear() && at.getMonth() === n.getMonth() && at.getDate() === n.getDate();
  const when = valid ? (today ? hm : `${dayMonth(at)} ${hm}`) : w.at;
  const quota = w.window ? `, when the ${w.window} window resets` : w.provider ? ", when quota resets" : "";
  const note = (w.note ?? "").trim();
  return {
    text: `Wakes ${when}${quota}`,
    title: `The agent wakes at ${when}${quota}${note ? ` and runs: ${note}` : ""}`,
  };
}

/** Build the ordered list of active ScheduledRule items (watches, wakes not already in watches, auto-settle). */
export function scheduledRulesOf(t: Thread, now: number): ScheduledRule[] {
  const out: ScheduledRule[] = [];
  const watchIds = new Set<string>();

  for (const w of t.waits ?? []) {
    watchIds.add(w.rule);
    out.push({
      kind: "watch",
      rule: w.rule,
      text: w.text,
      at: w.at,
      canSnooze: canSnoozeWait(t, w, now),
    });
  }

  // Deduplicate wakes against waits by structured `rule` ID (never by string prefix).
  for (const w of t.wakes ?? []) {
    if (watchIds.has(w.rule)) continue;
    const fmt = formatWakeItem(w, now);
    out.push({
      kind: "wake",
      rule: w.rule,
      text: fmt.text,
      title: fmt.title,
      at: w.at,
      canSnooze: canSnoozeWait(t, { rule: w.rule, text: fmt.text, at: w.at }, now),
    });
  }

  const settle = settleLine(t);
  if (settle) {
    out.push({
      kind: "settle",
      rule: "__settle__",
      text: settle[0].toUpperCase() + settle.slice(1),
      canCancel: !!t.settleWhenDone,
      cancelDisabled: t.settleWhenDone ? (unavailableReason(t, "thread.unsettle") ?? undefined) : undefined,
    });
  }

  return out;
}

/** True when the thread's waiting attention state is already represented by its scheduled watches. */
function waitCoveredByScheduledRules(t: Thread): boolean {
  if (t.attention.kind === "watch") return true;
  // Legacy host fallback (before Attention.kind existed): structured field check, never string-prefix matching.
  if (!t.attention.kind && (t.waits?.length ?? 0) > 0 && !t.quotaAccount && !t.failure && !t.handover && !t.machineWait) {
    return true;
  }
  return false;
}

/** Compute the primary live/agent status row above the composer (null when idle and no wait/quota notice applies). */
export function primaryComposerStatus(t: Thread, now: number): PrimaryComposerStatus | null {
  const stuck = t.unresponsive;
  if (stuck) {
    return { kind: "stuck", line: liveLine(t, now), reason: stuck.reason };
  }
  if (t.running || t.machineWait) {
    return { kind: "working", line: liveLine(t, now) };
  }
  const bgWait = waitLine(t, now);
  if (bgWait) {
    const quiet = t.tasks.some((x) => x.status === "running" && x.quietSince);
    return { kind: "bg-wait", line: bgWait, quiet };
  }
  const reason = t.attention.reason ?? "";
  const agents = t.tasks.some((x) => x.status === "running");
  const coveredByWatch = waitCoveredByScheduledRules(t);
  const why = t.attention.state === "waiting" && !coveredByWatch && !agents ? reason : "";
  const out = !why ? accountOutUntil(t, now) : null;
  const line = why || (out ? `Quota is out on this account until ${clockAt(out)} · a message now waits for the reset` : "");
  if (!line) return null;
  const quota = !!t.quotaAccount || !!out;
  const rawDetails = why && t.failure && isProviderWait(t.failure.class) ? failureDetails(t.failure) : "";
  return { kind: "wait", line, quota, rawDetails };
}

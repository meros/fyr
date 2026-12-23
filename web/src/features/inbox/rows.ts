// The text of an inbox row that needs you: the state word and the line after it. Pure; the desktop
// inbox and the phone inbox draw the same words (review 2026-11-15).

import { failureWords } from "../thread/failure-words.ts";
import { describeApproval } from "../thread/approvals.ts";
import { currentDecision } from "../../api/decode.ts";
import { clip, firstLine } from "../../ui/format.ts";
import { describeEffect } from "../../app/effects.ts";
import { onHold } from "../snooze-quiet/hold.ts";
import { headerPrs, prForEffect, threadPrs } from "../thread/offers.ts";
import type { AttentionState, Thread } from "../../state/types/thread.ts";
import type { Project } from "../../state/types/project.ts";
import { rowSummary } from "../thread/view.ts";

const LABEL: Record<AttentionState, string> = {
  asking: "Asking",
  failed: "Failed",
  blocked: "Blocked",
  done: "Done",
  working: "Working",
  waiting: "Waiting",
  seen: "Seen",
  snoozed: "Snoozed",
  settled: "Settled",
  archived: "Archived",
};

/** V0.row-calm: the most of a project name a row shows. */
const PROJECT_NAME_MAX = 14;

/** V0.135: a row shows its project as the icon before the title. The name goes on the second line, muted, only when
 *  the icon is not an image (a monogram or a glyph alone may not say which project it is) and no project filter is
 *  on (then every row is that project). */
export function rowProjectName(p: Pick<Project, "name" | "image"> | undefined, name: string, filter: string | null): string | null {
  if (filter || p?.image) return null;
  // V0.row-calm: a long project name is cut in the text, not by the box, so no gap is left before the "·" after it.
  return clip((p?.name ?? name) || "", PROJECT_NAME_MAX) || null;
}

export function stateLabel(s: AttentionState): string {
  return LABEL[s] ?? s;
}

/** V0.your-move, V0.settle-subgroup: what the owner has to do, the groups of Your move in their order. (V0.text-ask-nudge:
 *  a question Fyr only read in the agent's text is no longer a group; Fyr tells the agent, which asks on a card.) */
const NEEDS_GROUPS = [
  { key: "answer", label: "Answer" },
  { key: "approve", label: "Approve" },
  { key: "unblock", label: "Unblock" },
  { key: "settle", label: "Settle" },
] as const;
type NeedsGroup = (typeof NEEDS_GROUPS)[number]["key"];

const NEEDS_RANK: Record<string, number> = { answer: 0, approve: 1, unblock: 2, settle: 3 };

/** V0.your-move, V0.settle-subgroup: a question to answer, something to say yes to (an approval, a merge, a ready PR, a
 *  command to run), something broken, or an explicit settle offer. V0.row-group-code: the host sends the group as a code;
 *  the row never reads the reason's words. */
export function needsGroup(t: Thread): NeedsGroup {
  const g = t.attention.group;
  return g && g in NEEDS_RANK ? (g as NeedsGroup) : "unblock";
}

export function needsGroupRank(t: Thread): number {
  const g = t.attention.group;
  return g && g in NEEDS_RANK ? NEEDS_RANK[g] : 2;
}

/** V0.your-move: the group label each drawn row carries above it, by thread id: on the first row of each group. A row that
 *  left Your move and keeps its place (the open row) starts no group, and the open row whose group changed stays where
 *  it is, so no label shows twice. */
export function needsHeads(rows: Thread[]): Record<string, string> {
  const out: Record<string, string> = {};
  const seen = new Set<NeedsGroup>();
  for (const t of rows) {
    if (t.attention.section !== "needs") continue;
    const g = needsGroup(t);
    if (seen.has(g)) continue;
    seen.add(g);
    out[t.id] = NEEDS_GROUPS.find((x) => x.key === g)!.label;
  }
  return out;
}

/** The bold word: the open decision's kind while asking, else the attention reason or the state. */
export function rowState(t: Thread): string {
  const st = t.attention.state;
  if (st === "asking") {
    const d = currentDecision(t);
    if (d?.kind === "ask") {
      const n = d.questions?.length ?? 1;
      return n === 1 ? "1 question" : `${n} questions`;
    }
    // V0.row-calm, V0.readable-approvals: the word names the action, as "Merge #12" does; the line under it keeps the subject.
    if (d?.kind === "approval") return describeApproval(d, t.cwd).label;
    if (d?.kind === "effect") return describeEffect(d, prForEffect(t, d)).label;
  }
  // V0.thread-claims: a failed row says "Failed" and then the failure, as the chip and the push do; the message alone in
  // the state's place read as a sentence with no state.
  if (st === "failed") return "Failed";
  return blockedReason(t)?.word ?? (t.attention.reason || stateLabel(st));
}

/** V0.hold-and-stopped: what Stopped means, where a chip has room to say it. */
const STOPPED_WHY = "The agent stopped and did not say what it delivered or what it waits for";

/** V0.thread-claims: the state in the few words of a chip, and the why behind it. One function for the header chip of
 *  both fronts, so the chip says what the row says: "Merge", "1 question", "Failed", "Waiting", "Finished". An inbox row
 *  has room for the reason itself and keeps `rowState`; a chip does not, so a wait is "Waiting" with its reason as `why`. */
export function stateChip(t: Thread): { word: string; why: string } {
  const a = t.attention;
  switch (a.state) {
    case "asking":
      return { word: rowState(t), why: rowDetail(t) };
    case "failed":
      return { word: "Failed", why: failedWhy(t) };
    case "blocked": {
      const b = blockedReason(t);
      // A host before V0.thread-claims sends no word for an agent that does not respond: the reason is the why.
      return b ? { word: b.word, why: b.what } : { word: "Blocked", why: a.reason ?? "" };
    }
    case "working":
      return { word: a.reason || "Working", why: t.activity ?? "" };
    case "waiting":
      return { word: onHold(t) ? "On hold" : "Waiting", why: a.reason ?? "" };
    case "done":
    case "seen":
      return a.group === "stopped" ? { word: "Stopped", why: STOPPED_WHY } : { word: "Finished", why: "" };
    default:
      return { word: stateLabel(a.state), why: "" };
  }
}

/** The whole state in one line, for where there is room and no icon to lean on (the Details sheet, a row's spoken
 *  label): "Merge · Add login", "Waiting for CI on #846", "Finished, unread". A wait's reason says "Waiting" itself. */
export function stateLine(t: Thread): string {
  const st = t.attention.state;
  // The sections' words, not a second pair for the same two states.
  if (st === "done") return t.attention.group === "stopped" ? "Stopped, unread" : "Finished, unread";
  if (st === "seen") return t.attention.group === "stopped" ? "Stopped, seen" : "Finished, seen";
  const c = stateChip(t);
  if (st === "snoozed") return [c.word, t.attention.reason].filter(Boolean).join(" · ");
  if (st === "waiting") return c.why || c.word;
  return [c.word, c.why].filter(Boolean).join(" · ");
}

/** V0.row-calm: the row puts the short word ("Merge", "Run", "Settle") in the state's place and the rest on the line,
 *  so a long change title in the state colour does not fill the line. V0.row-group-code: the host sends both parts. */
export function blockedReason(t: Pick<Thread, "attention" | "changes">): { word: string; what: string } | null {
  const a = t.attention;
  if (a.state !== "blocked" || !a.reason) return null;
  return a.word ? { word: a.word, what: a.subject ?? "" } : null;
}

/** V0.row-calm: the state word names the row's only PR ("Merge #4170"), so a "#4170 ready" chip under it says nothing
 *  new. With several PRs on the thread, the chip stays so the "+N" count is not hidden (V0.multi-pr). */
export function stateNamesPr(t: Thread): boolean {
  const open = headerPrs(t);
  const prs = open.length ? open : threadPrs(t);
  if (prs.length === 1) return new RegExp(`#${prs[0].number}\\b`).test(rowState(t));
  if (prs.length > 1) return false;
  return !!t.pr && new RegExp(`#${t.pr.number}\\b`).test(rowState(t));
}

/** V0.row-calm: the detail after the state word, without what the state word already says. Its first part is left
 *  out when it names the same PR ("Merge #12" over "Merge pull request #12 · checks are green"), and a detail that
 *  starts with the state word loses that part, or only the word when nothing follows ("API error 529: overloaded" reads "529: overloaded"). */
export function rowDetail(t: Thread, o: { keys?: boolean } = {}): string {
  // A failure's message is never an echo of the word "Failed" ("Failed to connect" must stay whole).
  if (t.attention.state === "failed") return rowMeta(t, o);
  return trimEcho(rowState(t), rowMeta(t, o));
}

export function trimEcho(state: string, meta: string): string {
  const parts = meta.split(" · ");
  const ref = state.match(/#\d+\b/)?.[0];
  const head = parts[0];
  if (ref && new RegExp(`${ref}\\b`).test(head)) parts.shift();
  else if (state && head.toLowerCase().startsWith(state.toLowerCase())) {
    const rest = head.slice(state.length).replace(/^[\s:·,–-]+/, "");
    // With more parts after it the echo goes whole ("Update Fyr to a new version · Hardening" reads "Hardening");
    // alone, its tail is the news ("529: overloaded").
    if (rest && parts.length === 1) parts[0] = rest;
    else parts.shift();
  }
  return parts.join(" · ");
}

/** V0.error-voice: a failed thread's why in Fyr's voice. The host's reason when it wrote its own (a quota stop it
 *  rewrote); for one that is the provider's raw text, what happened, by the failure's class. */
export function failedWhy(t: Thread): string {
  const reason = t.attention.reason ?? "";
  const f = t.failure;
  if (!f) return reason;
  if (reason && reason !== f.message && reason !== firstLine(f.message)) return reason;
  return failureWords(f).what;
}

/** The line after it. `keys`: a failed row names the retry key (the desktop has a keyboard). */
export function rowMeta(t: Thread, o: { keys?: boolean } = {}): string {
  const st = t.attention.state;
  const d = currentDecision(t);
  if (st === "asking" && d) {
    // The asker is named on the card (U25); the row keeps the question, as the design draws it.
    if (d.kind === "ask") return d.questions?.[0]?.question ?? "";
    if (d.kind === "approval") {
      const a = describeApproval(d, t.cwd);
      return a.subject ? `${a.label} · ${a.subject}` : a.label;
    }
    if (d.kind === "effect") {
      const x = describeEffect(d, prForEffect(t, d));
      return `${x.title}${x.why ? " · " + x.why : ""}`;
    }
  }
  // V0.thread-claims: the host's reason, which rewrites a quota failure's stale countdown; the raw message for an older host.
  if (st === "failed") return `${failedWhy(t)}${o.keys ? " · r to retry" : ""}`;
  if (st === "working") return t.activity ?? "";
  const b = blockedReason(t);
  if (b) return [b.what, rowSummary(t)].filter(Boolean).join(" · ");
  return rowSummary(t);
}

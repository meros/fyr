// V0.catch-up: when the owner opens a thread that changed since they last looked, one compact block at the top of the
// conversation says what it asks of them now, the agent's last step, what changed (new messages, a CI change, a merge,
// a new PR) and offers the jump to where they left off. A suspended task is found again through a cue (Altmann and
// Trafton 2002); this is that cue. Pure: conversation-ui.tsx draws it, the same on the desktop and the phone.

import type { Attention } from "../../state/types/thread.ts";
import type { Change } from "../../state/types/change.ts";
import type { Item } from "../thread/conversation.ts";
import { counts } from "../../app/jumps.ts";
import { ago, clip, dayTime, oneLine } from "../../ui/format.ts";

/** What the block says. */
export interface CatchUp {
  /** the thread needs the owner: the row's reason ("2 questions", "Run: Make the old cluster read-only"), or null */
  asks: string | null;
  /** where that waits: the dock above the composer, a Run card in the conversation, or nowhere drawn */
  where: "dock" | "conversation" | null;
  /** the agent's last step, one line; null when it has said and done nothing */
  last: string | null;
  /** what changed since the look, each a short phrase, messages first */
  changed: string[];
  /** the key of the first message that arrived since the look: where the owner left off */
  from: string | null;
}

export interface CatchUpInput {
  /** the conversation's items, as built (each with its `at`) */
  items: Item[];
  changes: Change[];
  attention: Attention;
  /** a question, an approval or a Run card stands in the dock above the composer */
  docked: boolean;
  /** a Run card that waits for the owner stands in the conversation */
  waitingCard: boolean;
  /** the owner's last look, in ms; 0 when they never looked */
  since: number;
}

/** The owner's last look at a thread: the later of the host's seen mark (SPEC 6.4, shared by every front) and the
 *  time this front last left the thread with its end in view. 0 when neither is known. */
export function lookedAt(seenAt: string | null | undefined, left: number | undefined): number {
  const s = seenAt ? Date.parse(seenAt) || 0 : 0;
  return Math.max(s, left ?? 0);
}

const LAST_MAX = 120;

/** An agent's text as one line of plain words: the first line that says something, without Markdown marks. */
function plain(text: string): string {
  const line = text.split("\n").map((x) => x.trim()).find((x) => x && !/^```/.test(x)) ?? "";
  return oneLine(line.replace(/^#+\s*|^[-*>]\s+|^\d+\.\s+/, "").replace(/\*\*|__|`/g, ""), LAST_MAX);
}

/** The agent's last step: its last text, or the last tool call when that came after. */
export function lastStep(items: Item[]): string | null {
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.kind === "assistant" && !it.quiet) {
      const p = plain(it.text);
      if (p) return p;
    }
    if (it.kind === "tools") {
      const c = it.calls.at(-1);
      if (c) return clip(c.label || c.name, LAST_MAX);
    }
  }
  return null;
}

const after = (iso: string | undefined, since: number) => !!iso && (Date.parse(iso) || 0) > since;
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/**
 * What changed in the thread's changes since the look, one phrase each: a merge, a new pull request, CI that turned
 * red or green. A change whose facts did not move since (`touchedAt`) says nothing, so a poll that reads the same PR
 * again is not news. A dismissed PR is the owner's own doing and says nothing.
 */
export function changeNews(changes: Change[], since: number): string[] {
  const out: string[] = [];
  for (const c of changes) {
    const pr = c.pr;
    if (!pr?.number || c.dismissed) continue;
    const n = `#${pr.number}`;
    const state = (pr.state ?? "").toUpperCase();
    if (state === "MERGED") {
      if (after(pr.mergedAt ?? c.touchedAt, since)) out.push(`PR ${n} merged`);
      continue;
    }
    if (state === "CLOSED" || state === "MISSING") continue;
    const ci = pr.checks === "fail" ? "CI failing" : pr.checks === "pass" ? "CI passing" : "";
    if (after(c.createdAt, since)) out.push(ci ? `New PR ${n}, ${ci}` : `New PR ${n}`);
    else if (ci && after(c.touchedAt, since)) out.push(`${ci} on ${n}`);
  }
  return out;
}

/** The new messages since the look: what counts on the end arrow (V0.conversation-jumps), arrived after `since`. */
export function newMessages(items: Item[], since: number): { n: number; from: string | null } {
  let n = 0;
  let from: string | null = null;
  for (const it of items) {
    if (!counts(it) || !it.at || it.at <= since) continue;
    n++;
    from ??= it.key;
  }
  return { n, from };
}

/** When the owner last wrote in the thread (the composer or the live view), in ms; 0 when never. */
function ownAt(items: Item[]): number {
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.kind === "user" && (!it.from || it.from === "view")) return it.at ?? 0;
  }
  return 0;
}

/** The block's heading: "Since you looked · 38 min ago", or the day and time after a day. */
export function lookedLabel(since: number, now: number): string {
  const d = now - since;
  return d < 86_400_000 ? `${ago(d)} ago` : dayTime(new Date(since).toISOString(), now);
}

/**
 * The block for a thread opened at `since`, or null when there is nothing to catch up on: the owner never looked
 * (nothing to compare with), or nothing changed since. What it asks and the last step alone are not news: they are
 * always in the thread.
 */
export function catchUp(i: CatchUpInput): CatchUp | null {
  if (!i.since) return null;
  // The owner's own message is a look too (here or on another front): what came before it they had seen.
  const since = Math.max(i.since, ownAt(i.items));
  const msgs = newMessages(i.items, since);
  const news = changeNews(i.changes, since);
  if (!msgs.n && !news.length) return null;
  const needs = i.attention.section === "needs";
  return {
    asks: needs ? i.attention.reason || "Your move" : null,
    where: !needs ? null : i.docked ? "dock" : i.waitingCard ? "conversation" : null,
    last: lastStep(i.items),
    changed: [...(msgs.n ? [plural(msgs.n, "new message", "new messages")] : []), ...news],
    from: msgs.from,
  };
}

/** Why the block is not shown: nothing was new when the thread opened ("none"), or it went away by itself. It never
 *  comes back for the same look. */
export type CatchUpGone = "none" | "closed" | "jumped" | "read" | "passed" | "sent";

/**
 * Whether a scroll took the owner through the news: `read` once they left the end and came back to it (they scrolled
 * through what arrived), `passed` once the top of the view is above the first new message (they scrolled past it to
 * older ones). `fromTop` is that message's top in the scroller's content, null when it is not drawn.
 */
export function goneByScroll(s: { atEnd: boolean; wasAway: boolean; viewTop: number; fromTop: number | null }): CatchUpGone | null {
  if (s.atEnd) return s.wasAway ? "read" : null;
  if (s.fromTop !== null && s.viewTop <= s.fromTop) return "passed";
  return null;
}

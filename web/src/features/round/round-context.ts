// V0.round-question-context: what the thread showed (screenshots, images, HTML previews) and said for a question card
// in the Round. Pure: reads the thread's event timeline around the question's `decision.opened` event, using the same
// conversation builder and pacing rules as the thread view so process narration stays out of sight.

import type { HostId } from "../../state/hostid.ts";
import type { FyrEvent } from "../../state/types/events.ts";
import type { Decision } from "../../state/types/thread.ts";
import type { ContentUrls } from "../thread/attach.ts";
import { buildConversation, previewsOf, roles } from "../thread/conversation.ts";
import type { PreviewCard } from "../thread/previews.ts";

export type QuestionContextItem =
  | { kind: "preview"; key: string; card: PreviewCard }
  | { kind: "assistant"; key: string; text: string };

export interface QuestionContext {
  /** Previews and outcome assistant messages for this question, in chronological order. */
  items: QuestionContextItem[];
  /** Every preview card in `items`, in log order (for the full-screen viewer). */
  previews: PreviewCard[];
  /** Previews from earlier in the thread (before the owner's last message or answered question), newest first. */
  earlierPreviews: PreviewCard[];
}

export type QuestionContextBlock =
  | { kind: "images"; key: string; cards: PreviewCard[] }
  | { kind: "preview"; key: string; card: PreviewCard }
  | { kind: "assistant"; key: string; text: string };

const EMPTY: QuestionContext = { items: [], previews: [], earlierPreviews: [] };

function rec(v: unknown): Record<string, unknown> | null {
  return v && typeof v === "object" ? (v as Record<string, unknown>) : null;
}

function str(v: unknown): string {
  return typeof v === "string" ? v : "";
}

/** True when `e` marks an owner input boundary (a message the owner sent, or a question they answered or cancelled),
 *  not a Fyr system notice, a message from another thread, or a mid-run tool approval. */
function isOwnerBoundary(e: FyrEvent, askIds: ReadonlySet<string>): boolean {
  const d = rec(e.data);
  if (e.type === "user") {
    const text = str(d?.text);
    if (/^\[Fyr\]/.test(text)) return false;
    const from = str(d?.from);
    if (from && from !== "view") return false;
    return true;
  }
  if (e.type === "decision.closed") {
    if (!d || d.gate === true || d.void === true || d.replaced || d.auto === true || d.answer === "withdrawn") return false;
    const id = str(d.id);
    return d.asked === true || d.cancelled === true || (!!id && askIds.has(id));
  }
  return false;
}

/** Extract the previews and agent message(s) that belong to `decision` from the thread's event timeline. */
export function askContext(
  events: readonly FyrEvent[],
  decision: Pick<Decision, "id" | "questions">,
  opts: { host?: HostId; urls?: ContentUrls; outbox?: string[] } = {},
): QuestionContext {
  if (!events.length) return EMPTY;

  const askIds = new Set<string>();
  let openIdx = -1;
  for (let i = 0; i < events.length; i++) {
    const e = events[i];
    if (e.type !== "decision.opened") continue;
    const d = rec(rec(e.data)?.decision);
    const id = str(d?.id);
    if (id && d?.kind === "ask") askIds.add(id);
    if (id && id === decision.id) openIdx = i;
  }
  const anchor = openIdx >= 0 ? openIdx : events.length - 1;

  // Walk backwards to the owner's last message or answered question.
  let start = 0;
  for (let i = anchor - 1; i >= 0; i--) {
    if (isOwnerBoundary(events[i], askIds)) {
      start = i + 1;
      break;
    }
  }

  // Walk forwards to the end of the asking run so previews or messages emitted right after an async `ask` are kept.
  let end = anchor;
  for (let i = anchor + 1; i < events.length; i++) {
    const e = events[i];
    if (e.type === "run.ended") {
      end = i;
      break;
    }
    if (e.type === "run.started" || isOwnerBoundary(e, askIds)) break;
    end = i;
  }

  const slice = events.slice(start, end + 1);
  // Match conversationBuilder's run numbering (1-based) to identify the run that opened the question.
  let askRun = 0;
  for (let i = 0; i <= anchor - start; i++) {
    if (slice[i]?.type === "run.started") askRun++;
  }

  const built = buildConversation(slice, { host: opts.host, urls: opts.urls, outbox: opts.outbox });
  const rs = roles(built);

  const hasAskRunMsg = built.some(
    (it, i) => it.kind === "assistant" && !it.quiet && rs[i] === "outcome" && (askRun > 0 ? it.run === askRun : it.run === undefined),
  );
  let lastMsgIdx = -1;
  if (!hasAskRunMsg) {
    for (let i = 0; i < built.length; i++) {
      const it = built[i];
      if (it.kind === "assistant" && !it.quiet && rs[i] === "outcome") lastMsgIdx = i;
    }
  }

  const soloQuestion = decision.questions?.length === 1 ? decision.questions[0].question.trim() : "";
  const items: QuestionContextItem[] = [];
  const previews: PreviewCard[] = [];

  for (let i = 0; i < built.length; i++) {
    const it = built[i];
    if (it.kind === "preview") {
      items.push({ kind: "preview", key: it.key, card: it.card });
      previews.push(it.card);
    } else if (it.kind === "assistant" && !it.quiet && rs[i] === "outcome") {
      const keep = hasAskRunMsg ? (askRun > 0 ? it.run === askRun : it.run === undefined) : i === lastMsgIdx;
      if (!keep) continue;
      if (soloQuestion && it.text.trim() === soloQuestion) continue;
      items.push({ kind: "assistant", key: it.key, text: it.text });
    }
  }

  const shownIds = new Set(previews.map((c) => c.attachmentId));
  const earlierPreviews =
    start > 0
      ? previewsOf(events.slice(0, start) as FyrEvent[], opts.host, opts.urls)
          .filter((c) => !shownIds.has(c.attachmentId))
          .reverse()
      : [];

  return { items, previews, earlierPreviews };
}

/** Group consecutive image previews so desktop can lay out alternatives side by side; HTML previews and messages stay
 *  full-width in their original order. */
export function groupContextItems(items: readonly QuestionContextItem[]): QuestionContextBlock[] {
  const out: QuestionContextBlock[] = [];
  for (const it of items) {
    if (it.kind === "preview" && it.card.kind === "image") {
      const last = out[out.length - 1];
      if (last?.kind === "images") {
        last.cards.push(it.card);
        continue;
      }
      out.push({ kind: "images", key: it.key, cards: [it.card] });
    } else if (it.kind === "preview") {
      out.push({ kind: "preview", key: it.key, card: it.card });
    } else {
      out.push({ kind: "assistant", key: it.key, text: it.text });
    }
  }
  return out;
}

export function earlierPreviewsLabel(count: number): string {
  return count === 1 ? "1 earlier preview in this thread" : `${count} earlier previews in this thread`;
}

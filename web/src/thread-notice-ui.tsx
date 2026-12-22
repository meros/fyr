// Thread Notice Slot (Decision 0049 Pillar 1.2): renders at most ONE priority-ordered contextual bar
// directly under the thread header: UndeclaredStrip > LeftoverStrip > HandoverLinkBar > ArrivedBar > GoalOfferBar.
// Shared across desktop (ThreadPane) and phone (MThread).
import type { AnswerMove } from "./arrived.ts";
import { ArrivedBar } from "./arrived-bar.tsx";
import { HandoverLinkBar } from "./handover-ui.tsx";
import { findLeftovers } from "./leftovers.ts";
import { LeftoverStrip } from "./leftovers-ui.tsx";
import { useLoad } from "./load-ui.tsx";
import { useContext } from "preact/hooks";
import { useGoalOffer } from "./app-goals.tsx";
import { GoalOfferBar } from "./goal-ui.tsx";
import { ThreadsContext } from "./thread-context.ts";
import { pickThreadNotice } from "./thread-notice.ts";
import type { Thread } from "./types/thread.ts";
import { findUndeclared, stripView } from "./undeclared.ts";
import { UndeclaredStrip } from "./undeclared-ui.tsx";

export interface ThreadNoticeSlotProps {
  t: Thread;
  now: number;
  phone?: boolean;
  /** On phone when a decision card is open, only ArrivedBar shows under the header. */
  cardOpen?: boolean;
  arrived?: { a: AnswerMove; onBack(): void; onDismiss(): void } | null;
}

export function ThreadNoticeSlot({ t, now, phone, cardOpen, arrived }: ThreadNoticeSlotProps) {
  const load = useLoad();
  const und = findUndeclared(load, t.id);
  const hasUndeclared = !!(und && stripView(und.h, und.u));
  const hasLeftovers = !!findLeftovers(load, t.id);
  const hasHandover = !!(t.handedOverTo || t.handedOverFrom);
  const hasArrived = !!(arrived && arrived.a.to === t.id);

  const offer = useGoalOffer(t, useContext(ThreadsContext));

  const kind = pickThreadNotice({
    hasUndeclared,
    hasLeftovers,
    hasHandover,
    hasArrived,
    hasGoalOffer: offer > 0,
    cardOpen,
  });

  if (!kind) return null;
  if (kind === "undeclared") return <UndeclaredStrip id={t.id} />;
  if (kind === "leftovers") return <LeftoverStrip id={t.id} now={now} />;
  if (kind === "handover") return <HandoverLinkBar t={t} phone={phone} />;
  if (kind === "goal") return <GoalOfferBar t={t} n={offer} phone={phone} />;
  return <ArrivedBar phone={phone} a={arrived!.a} onBack={arrived!.onBack} onDismiss={arrived!.onDismiss} />;
}

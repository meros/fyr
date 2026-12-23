// V0.wakeups-via-watch, Decision 0049 Pillar 1: the agent's armed wake-up as a read-only chip, shared by
// the inbox rows on both desktop and phone (row-ui.tsx), so a thread waiting on a timer reads apart from a
// finished one. Cancellation lives in ComposerStatusBar and ThreadDetails.

import { wakeChip } from "./offers.ts";
import type { Thread } from "../../state/types/thread.ts";

const CLOCK = (
  <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <circle cx="12" cy="12" r="9" />
    <path d="M12 7v5l3 2" />
  </svg>
);

/** The chip in the class of its slot ("pr" on a row). `bare` omits the leading "wakes " word on settled rows. */
export function WakeChip({ t, now, cls, bare }: { t: Pick<Thread, "wakes">; now: number; cls: string; bare?: boolean }) {
  const w = wakeChip(t, now);
  if (!w) return null;
  return (
    <span class={`${cls} wake`} title={w.title} aria-label={bare ? w.text : undefined}>
      {CLOCK}
      <span>{bare ? w.text.replace(/^wakes /, "") : w.text}</span>
    </span>
  );
}

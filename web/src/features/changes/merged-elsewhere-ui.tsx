// V0.merged-card-goes: the merge card of a PR that ended on GitHub, in the place where it stood, on both fronts.

import { useEffect, useRef, useState } from "preact/hooks";
import type { Decision, Thread } from "../../state/types/thread.ts";
import { useFront } from "../../app/front.ts";
import { DecisionHead } from "../thread/decision-ui.tsx";
import { ActionCard, ActionRow } from "../../ui/index.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { mergedElsewhere, mergedElsewhereText, type MergedElsewhere } from "./merged-elsewhere.ts";

/** How long the card stays to be read before it goes by itself; longer while a pointer or the focus is on it. */
const STAY_MS = 8000;

/** The open thread's merge ask that its PR's end on GitHub just closed, until the owner lets it go or it was read. Only
 *  with no other decision open: the next one takes the place, as after any answer. */
export function useMergedElsewhere(t: Thread, decision: Decision | null | undefined): { gone: MergedElsewhere | null; close(): void } {
  const shown = useRef<{ thread: string; d: Decision } | null>(null);
  const gone = useRef<{ thread: string; m: MergedElsewhere } | null>(null);
  const [, redraw] = useState(0);
  if (gone.current && (gone.current.thread !== t.id || decision)) gone.current = null;
  if (decision) shown.current = { thread: t.id, d: decision };
  else if (shown.current) {
    // Read in the same render that loses the ask, so the card changes in place and never flashes away.
    const m = shown.current.thread === t.id ? mergedElsewhere(shown.current.d, t) : null;
    if (m) gone.current = { thread: t.id, m };
    shown.current = null;
  }
  return {
    gone: gone.current?.m ?? null,
    close: () => {
      gone.current = null;
      redraw((n) => n + 1);
    },
  };
}

/** `collapsed` and `onCollapse` are the phone's fold (its screen is short): the card keeps the fold its ask had. */
export function MergedElsewhereCard({ m, onClose, collapsed, onCollapse }: { m: MergedElsewhere; onClose(): void; collapsed?: boolean; onCollapse?(): void }) {
  const { phone } = useFront();
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const at = Date.now();
    const id = setInterval(() => {
      const held = !!ref.current && (ref.current.matches(":hover") || ref.current.contains(document.activeElement));
      if (Date.now() - at >= STAY_MS && !held) close.current();
    }, 1000);
    return () => clearInterval(id);
  }, [m.id]);
  return (
    // No box of its own: the card is the same child of the thread's column as the one it follows.
    <div ref={ref} class="gonecard" style={{ display: "contents" }} role="status">
      <ActionCard
        kind="merge"
        tone="neutral"
        docked
        collapsed={collapsed}
        onCollapse={onCollapse}
        collapseLabel={collapsed ? "Show the card" : "Show the conversation"}
        class={phone ? "m-ask dcard" : "ask dcard"}
        headerClass={phone ? "m-ah" : "ah"}
        bodyClass={phone ? "m-abody" : "ab"}
        icon={<StateIcon state="seen" size={14} />}
        header={<DecisionHead text={`${m.ref === "The PR" ? "Merge" : `Merge ${m.ref}`} · ${m.merged ? "merged" : "closed"} on GitHub`} />}
        lead={<div class={phone ? "m-q" : "q"}>{mergedElsewhereText(m)}</div>}
      >
        <p class="eff-what">This no longer waits for you.</p>
        <ActionRow actions={[{ id: "close", label: "Close", onClick: onClose }]} />
      </ActionCard>
    </div>
  );
}

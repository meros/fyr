// Shared pinned + section list for the desktop inbox (inbox.tsx) and the phone inbox (phone.tsx).
// Differences between the two fronts are limited to touch size, hover tooltips and keyboard hints.

import { Fragment, type ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import type { Thread } from "../../state/types/thread.ts";
import { QueueOrder, queuedRows, useSlotQueue, type SlotRowArgs } from "./slot-queue-ui.tsx";
import { InvariantCards } from "../hosts/invariants-ui.tsx";
import { NeedsGroupHead, PIN_ICON, ResumeAllButton, SectionTitle, SettleAllButton, sectionHead, type RowDensity } from "./row-ui.tsx";
import { SECTIONS, type SectionKey, type Sections } from "./inbox-order.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { count } from "../../ui/format.ts";
import { stripCount } from "../../app/mobile.ts";
import { lensCount } from "./lens-ui.tsx";
import { Button } from "../../ui/index.ts";
import type { Guest } from "./selection.ts";
import { inboxSectionView } from "./inbox-sections.ts";
import { useFront } from "../../app/front.ts";

export interface InboxSectionsProps {
  /** what the filters let through: the counts */
  sec: Sections;
  /** V0.one-needs-count: Your move's number: what waits, where a goal's row may hold several and a pinned one sits above */
  yours: number;
  /** V0.192: the rows: `sec`, with the current thread in its place when the filters hide it */
  rows: Sections;
  /** V0.192: the row that is drawn only because it is the current thread */
  guest: Guest | null;
  now: number;
  open: Partial<Record<SectionKey, boolean>>;
  expanded: Partial<Record<SectionKey, boolean>>;
  /** phone multi-select mode hides Reorder queue and Settle all */
  selecting?: boolean;
  onToggle(k: SectionKey): void;
  onExpand(k: SectionKey): void;
  /** V0.settle-subgroup, V0.ux-inbox-vocabulary-queue: "Settle all" on Your move -> Settle (sweep=false) and Finished (sweep=true) */
  onSettleAll?(ids: string[], sweep?: boolean): unknown;
  /** V0.hold-and-stopped: "Resume all" on a holder's threads in Moving */
  onResumeAll?(ids: string[]): unknown;
  /** V0.round: start a round over Your move */
  onRound?(): void;
  onOpenThread(id: string): void;
  /** Renders one row; `queue` is set while reordering the queue in Moving. */
  renderRow(t: Thread, ctx: { density: RowDensity; queue?: SlotRowArgs }): ComponentChildren;
}

export function InboxSections(p: InboxSectionsProps) {
  const { phone } = useFront();
  const queue = useSlotQueue();
  // V0.queue-in-moving: Moving draws the queue in order while the owner reorders it (their press on "Reorder queue")
  const [ordering, setOrdering] = useState(false);
  // The mode ends when no queued thread is left to draw, so a later queue never opens it by itself (V0.no-interrupt).
  const anyQueued = queuedRows(queue, p.rows.working).length > 0;
  useEffect(() => {
    if (!anyQueued) setOrdering(false);
  }, [anyQueued]);

  const Wrap = phone ? "section" : "div";
  const idPrefix = phone ? "m-sec-" : "sec-";
  const fmt = phone ? stripCount : count;

  return (
    <>
      {p.rows.pinned.length > 0 && (
        // V0.104, V0.ux-inbox-vocabulary-queue: pinned threads sit above every section with uniform compact density;
        // any Your move action still renders inline via ThreadRow's action slot.
        <Wrap id={`${idPrefix}pinned`}>
          <div class={phone ? "m-sec" : "sec"} data-mk="sec:pinned">
            <SectionTitle label="Pinned" icon={PIN_ICON} n={p.sec.pinned.length} shown={fmt(p.sec.pinned.length)} mk="pinned" />
          </div>
          {p.rows.pinned.map((t) => p.renderRow(t, { density: "compact" }))}
        </Wrap>
      )}
      {SECTIONS.map((s) => {
        const v = inboxSectionView({
          key: s.key,
          sec: p.sec,
          rows: p.rows,
          open: p.open,
          expanded: p.expanded,
          guest: p.guest,
          queue,
          ordering,
          selecting: p.selecting,
          now: p.now,
          phone,
        });
        const showFinishedSettle = s.key === "seen" && v.open && !p.selecting && v.finishedSettle.any && !!p.onSettleAll;
        const n = s.key === "needs" ? p.yours : v.list.length;
        const showRound = s.key === "needs" && n > 0 && !p.selecting && !!p.onRound;
        const hasBtn = v.reorder || showFinishedSettle || showRound;
        return (
          <Wrap key={s.key} id={`${idPrefix}${s.key}`}>
            <div
              class={phone ? `m-sec${hasBtn ? " hasbtn" : ""}` : `sec${v.list.length ? " tog" : ""}`}
              data-mk={`sec:${s.key}`}
              {...sectionHead({ n: v.list.length, open: v.open, toggle: () => p.onToggle(s.key) })}
              title={!phone && v.list.length ? (v.open ? "Collapse" : "Expand") : undefined}
            >
              {/* Touch readability: 16 px icon on phone vs 14 px on desktop. */}
              <SectionTitle label={s.label} icon={<StateIcon state={s.state} size={phone ? 16 : 14} />} n={n} shown={lensCount(s.key, n, fmt)} open={v.list.length ? v.open : undefined} attention={s.key === "needs"} mk={s.key} />
              {/* Header action button (Reorder queue on Moving, Settle all on Finished) takes the hint slot on both fronts. */}
              {v.reorder ? (
                <Button
                  variant={v.ord ? "primary" : "default"}
                  size={phone ? "sm" : "xs"}
                  class={phone ? `m-sbtn${v.ord ? " on" : ""}` : "sbtn"}
                  data-mk="reorder-queue"
                  aria-pressed={v.ord}
                  title={!phone ? (v.ord ? "Put the rows back in their places" : "Change which waiting job runs first") : undefined}
                  onClick={(e) => {
                    e.stopPropagation(); // the header toggles its section
                    setOrdering(!v.ord);
                  }}
                >
                  {v.ord ? "Done" : "Reorder queue"}
                </Button>
              ) : showRound ? (
                <Button
                  size={phone ? "sm" : "xs"}
                  class={phone ? "m-sbtn" : "sbtn"}
                  data-mk="start-round"
                  title={!phone ? "Answer Your move one card at a time (a)" : undefined}
                  onClick={(e) => {
                    e.stopPropagation(); // the header toggles its section
                    p.onRound?.();
                  }}
                >
                  Start round
                </Button>
              ) : showFinishedSettle ? (
                <SettleAllButton
                  title={phone ? "Settle seen threads in Finished (keeps unread and pinned)" : "Settle seen threads in Finished (⇧E; keeps unread and pinned)"}
                  onSettle={() => p.onSettleAll?.(v.finishedSettle.ids, true)}
                />
              ) : (
                v.hint && <span class="h ell">{v.hint}</span>
              )}
            </div>
            {v.ord && <QueueOrder queue={queue} threads={v.inQueue} row={(t, a) => p.renderRow(t, { density: "compact", queue: a })} />}
            {s.key === "needs" && <InvariantCards now={p.now} onOpen={p.onOpenThread} />}
            {v.shown.map((t) =>
              s.key === "needs" ? (
                <Fragment key={t.id}>
                  {v.heads[t.id] && (
                    <NeedsGroupHead
                      label={v.heads[t.id]}
                      action={
                        v.heads[t.id] === "Settle" && v.settleOffers.any && p.onSettleAll && !p.selecting ? (
                          <SettleAllButton onSettle={() => p.onSettleAll?.(v.settleOffers.ids, false)} />
                        ) : undefined
                      }
                    />
                  )}
                  {p.renderRow(t, { density: "needs" })}
                </Fragment>
              ) : v.holds[t.id] ? (
                <Fragment key={t.id}>
                  <NeedsGroupHead
                    mk="hold"
                    label={v.holds[t.id].label}
                    action={v.holds[t.id].ids.length > 0 && p.onResumeAll && !p.selecting ? <ResumeAllButton onResume={() => p.onResumeAll?.(v.holds[t.id].ids)} /> : undefined}
                  />
                  {p.renderRow(t, { density: "compact" })}
                </Fragment>
              ) : (
                p.renderRow(t, { density: "compact" })
              ),
            )}
            {v.hasMore && (
              <Button variant="ghost" size={phone ? undefined : "sm"} class={phone ? "m-more" : "more"} data-mk={`more:${s.key}`} onClick={() => p.onExpand(s.key)}>
                Show all {v.rows.length.toLocaleString()}
              </Button>
            )}
          </Wrap>
        );
      })}
    </>
  );
}

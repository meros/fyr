// Shared pinned + section list for the desktop inbox (inbox.tsx) and the phone inbox (phone.tsx).
// Differences between the two fronts are limited to touch size, hover tooltips and keyboard hints.

import { Fragment, type ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import type { Thread } from "./types.ts";
import { QueueOrder, queuedRows, useSlotQueue, type SlotRowArgs } from "./slot-queue-ui.tsx";
import { InvariantCards } from "./invariants-ui.tsx";
import { HideClock, NeedsGroupHead, PIN_ICON, SectionTitle, SettleAllButton, hideUse, sectionHead } from "./row-ui.tsx";
import { SECTIONS, type SectionKey, type Sections } from "./store.ts";
import { StateIcon } from "./icons.tsx";
import { count } from "./format.ts";
import { stripCount } from "./mobile.ts";
import { lensCount } from "./lens-ui.tsx";
import { Button } from "./ui/index.ts";
import type { Guest } from "./selection.ts";
import { inboxSectionView } from "./inbox-sections.ts";

export interface InboxSectionsProps {
  phone?: boolean;
  /** what the filters let through: the counts */
  sec: Sections;
  /** V0.192: the rows: `sec`, with the current thread in its place when the filters hide it */
  rows: Sections;
  /** V0.192: the row that is drawn only because it is the current thread */
  guest: Guest | null;
  now: number;
  open: Partial<Record<SectionKey, boolean>>;
  expanded: Partial<Record<SectionKey, boolean>>;
  /** V0.48, V0.196: sections that close by themselves, with their deadline (ms) */
  autoHideAt?: Partial<Record<SectionKey, number>>;
  /** phone multi-select mode hides Reorder queue and Settle all */
  selecting?: boolean;
  onToggle(k: SectionKey): void;
  onExpand(k: SectionKey): void;
  onSectionActivity?(k: SectionKey): void;
  /** V0.settle-subgroup: Your move -> Settle sub-group header's "Settle all" */
  onSettleAll?(ids: string[]): unknown;
  onOpenThread(id: string): void;
  /** Renders one row; `queue` is set while reordering the queue in Moving. */
  renderRow(t: Thread, ctx: { needs: boolean; queue?: SlotRowArgs }): ComponentChildren;
}

export function InboxSections(p: InboxSectionsProps) {
  const phone = !!p.phone;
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
        // V0.104: the pinned threads, above every section and always open; each keeps its section's row shape.
        <Wrap id={`${idPrefix}pinned`}>
          <div class={phone ? "m-sec" : "sec"} data-mk="sec:pinned">
            <SectionTitle label="Pinned" icon={PIN_ICON} n={p.sec.pinned.length} shown={fmt(p.sec.pinned.length)} mk="pinned" />
          </div>
          {p.rows.pinned.map((t) => p.renderRow(t, { needs: t.attention.section === "needs" }))}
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
          autoHideAt: p.autoHideAt,
          now: p.now,
          phone,
        });
        return (
          <Wrap key={s.key} id={`${idPrefix}${s.key}`} {...hideUse(v.hideAt !== undefined, () => p.onSectionActivity?.(s.key))}>
            <div
              class={phone ? `m-sec${v.reorder ? " hasbtn" : ""}` : `sec${v.list.length ? " tog" : ""}`}
              data-mk={`sec:${s.key}`}
              {...sectionHead({ n: v.list.length, open: v.open, toggle: () => p.onToggle(s.key) })}
              title={!phone && v.list.length ? (v.open ? "Collapse" : "Expand") : undefined}
            >
              {/* Touch readability: 16 px icon on phone vs 14 px on desktop. */}
              <SectionTitle label={s.label} icon={<StateIcon state={s.state} size={phone ? 16 : 14} />} n={v.list.length} shown={lensCount(s.key, v.list.length, fmt)} open={v.open} attention={s.key === "needs"} mk={s.key} />
              {v.hideAt !== undefined && <HideClock at={v.hideAt} />}
              {/* The reorder button takes the hint's room on both fronts so the section's name is not cut. */}
              {v.reorder ? (
                <Button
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
              ) : (
                v.hint && <span class="h ell">{v.hint}</span>
              )}
            </div>
            {v.ord && <QueueOrder phone={phone} queue={queue} threads={v.inQueue} row={(t, a) => p.renderRow(t, { needs: false, queue: a })} />}
            {s.key === "needs" && <InvariantCards phone={phone} now={p.now} onOpen={p.onOpenThread} />}
            {v.shown.map((t) =>
              s.key === "needs" ? (
                <Fragment key={t.id}>
                  {v.heads[t.id] && (
                    <NeedsGroupHead
                      label={v.heads[t.id]}
                      action={
                        v.heads[t.id] === "Settle" && v.settleOffers.any && p.onSettleAll && !p.selecting ? (
                          <SettleAllButton phone={phone} onSettle={() => p.onSettleAll?.(v.settleOffers.ids)} />
                        ) : undefined
                      }
                    />
                  )}
                  {p.renderRow(t, { needs: true })}
                </Fragment>
              ) : (
                p.renderRow(t, { needs: false })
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

// Shared pinned + section list for the desktop inbox (inbox.tsx) and the phone inbox (phone.tsx).
// Differences between the two fronts are limited to touch size, hover tooltips and keyboard hints.

import { Fragment, type ComponentChildren, type VNode } from "preact";
import { useContext, useEffect, useMemo, useState } from "preact/hooks";
import type { Thread } from "../../state/types/thread.ts";
import { QueueOrder, queuedRows, useSlotQueue, type SlotRowArgs } from "./slot-queue-ui.tsx";
import { InvariantCards } from "../hosts/invariants-ui.tsx";
import { GroupFold, NeedsGroupHead, PIN_ICON, ResumeAllButton, SectionTitle, SettleAllButton, sectionHead, type RowDensity } from "./row-ui.tsx";
import { SECTIONS, restKey, rowKey, type SectionKey, type Sections } from "./inbox-order.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { count } from "../../ui/format.ts";
import { stripCount } from "../../app/mobile.ts";
import { lensCount } from "./lens-ui.tsx";
import { Button } from "../../ui/index.ts";
import type { Guest } from "./selection.ts";
import { groupView, heldIds, inboxSectionView } from "./inbox-sections.ts";
import { elsewhereLine, groupLine, restLine } from "../goals/goals.ts";
import { useGoals } from "../../app/app-goals.tsx";
import { ThreadsContext } from "../thread/thread-context.ts";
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
  /** V0.workspace-section: the workspaces the owner unfolded, and the finished lines in them (`restKey`) */
  unfolded?: ReadonlySet<string>;
  /** the arrow of a workspace's row, or its finished line */
  onFold?(key: string): void;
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
  renderRow(t: Thread, ctx: RowContext): ComponentChildren;
}

export interface RowContext {
  density: RowDensity;
  queue?: SlotRowArgs;
  /** V0.workspace-section: a workspace's fixed row: its arrow, and its words */
  lead?: VNode;
  line?: string;
  /** false: the row is not marked although it is the open one, because its workspace's ask in Your move is */
  marked?: boolean;
  /** V0.workspace-section: the workspace of a thread drawn outside its group */
  ws?: string;
  /** V0.lead-row: the thread leads its workspace */
  leads?: boolean;
}

const NONE: ReadonlySet<string> = new Set();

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

  const goalOf = useGoals().of;
  const all = useContext(ThreadsContext);
  const unfolded = p.unfolded ?? NONE;
  const held = useMemo(() => heldIds(p.rows), [p.rows]);
  const inOrder = ordering ? queuedRows(queue, Object.values(p.rows.groups).flatMap((g) => [...g.members, ...g.rest])) : [];
  /** A row of a thread outside its workspace's group says which workspace it is in. */
  const lone = (t: Thread, ctx: RowContext) => {
    const g = t.goal ? undefined : goalOf.get(t.id);
    return p.renderRow(t, g && !g.finishedAt ? { ...ctx, ws: g.title || "Untitled", leads: g.lead === t.id } : ctx);
  };
  const workspace = (t: Thread) => {
    const g = t.goal!;
    const group = p.rows.groups[t.id];
    const v = groupView(g, group, { unfolded, guest: p.guest, threads: all, drawn: held, now: p.now, ordering: inOrder });
    const elsewhere = elsewhereLine(group, v.hidden);
    const rest = restLine(group);
    return (
      <Fragment key={t.id}>
        {p.renderRow(t, {
          density: "compact",
          lead: <GroupFold title={t.title} open={v.open} none={!v.any} onToggle={() => p.onFold?.(g.id)} />,
          line: groupLine(g, group, all, v.open),
          marked: !p.rows.needs.some((x) => x.goalAsk && x.id === t.id),
        })}
        {(v.open || v.members.length + v.rest.length > 0) && (
          <div class={phone ? "wsg phone" : "wsg"} role="group" aria-label={`Threads of ${t.title || "this workspace"}`}>
            {v.members.map((m) => p.renderRow(m, { density: "compact", leads: m.id === g.lead }))}
            {v.open && v.held.n > 0 && (
              <NeedsGroupHead mk={`hold:${g.id}`} label={`${v.held.n} on hold`} action={v.held.ids.length > 0 && p.onResumeAll && !p.selecting ? <ResumeAllButton onResume={() => p.onResumeAll?.(v.held.ids)} /> : undefined} />
            )}
            {v.open && elsewhere && (
              <div class="wsn" data-mk={`wsn:${g.id}`}>
                {elsewhere}
              </div>
            )}
            {v.open && rest && (
              <button type="button" class={`wsr${v.restOpen ? " open" : ""}`} data-mk={`wsr:${g.id}`} aria-expanded={v.restOpen} onClick={(e) => (p.onFold?.(restKey(g.id)), e.detail && e.currentTarget.blur())}>
                <svg viewBox="0 0 12 12" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M4.5 2.5 8 6l-3.5 3.5" />
                </svg>
                <span class="ell">{rest}</span>
              </button>
            )}
            {v.rest.map((m) => p.renderRow(m, { density: "compact", leads: m.id === g.lead }))}
          </div>
        )}
      </Fragment>
    );
  };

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
          {p.rows.pinned.map((t) => lone(t, { density: "compact" }))}
        </Wrap>
      )}
      {SECTIONS.map((s) => {
        if (s.key === "workspaces" && !p.rows.workspaces.length) return null; // V0.workspace-section: no open workspace, no section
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
        // V0.calm-5x: empty sections take no vertical space in the inbox list.
        if (v.list.length === 0 && v.rows.length === 0 && !v.reorder) return null;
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
            {/* The current thread behind the folded section, alone (V0.192). */}
            {s.key === "workspaces" && !v.open && Object.values(p.rows.groups).flatMap((g) => [...g.members, ...g.rest]).filter((t) => t.id === p.guest?.id).map((t) => lone(t, { density: "compact" }))}
            {v.shown.map((t) =>
              s.key === "workspaces" ? (
                workspace(t)
              ) : s.key === "needs" ? (
                <Fragment key={rowKey(t)}>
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
                  {lone(t, { density: "needs" })}
                </Fragment>
              ) : v.holds[t.id] ? (
                <Fragment key={t.id}>
                  <NeedsGroupHead
                    mk="hold"
                    label={v.holds[t.id].label}
                    action={v.holds[t.id].ids.length > 0 && p.onResumeAll && !p.selecting ? <ResumeAllButton onResume={() => p.onResumeAll?.(v.holds[t.id].ids)} /> : undefined}
                  />
                  {lone(t, { density: "compact" })}
                </Fragment>
              ) : (
                lone(t, { density: "compact" })
              ),
            )}
            {v.peekingUnread && v.hiddenSeen > 0 && (
              <Button variant="ghost" size={phone ? undefined : "sm"} class={phone ? "m-more" : "more"} data-mk="more:seen-hidden" onClick={() => p.onToggle("seen")}>
                Show {v.hiddenSeen.toLocaleString()} seen
              </Button>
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

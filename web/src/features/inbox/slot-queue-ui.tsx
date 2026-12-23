// SPEC V0.queue-in-moving (amends V0.137, V0.163, V0.waiting-folds): a thread that waits for room for a heavy job is in
// Moving without you, at its own place there (its line says "Queued 2nd"); there is no queue section. The owner still
// sets the order: the section's "Reorder queue" (both fronts) draws the queue in place of its rows, one part per host,
// Fyr's own waits pinned on top, each thread's place ("#2") and the reorder control of V0.119 (4). "Done" puts the rows
// back in their places. One component for the desktop list and the phone inbox; each front draws its own row (`row`).

import type { ComponentChildren, VNode } from "preact";
import { useMemo } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import { slotsOf } from "../hosts/host-load.ts";
import { patchSlots, refreshLoad, useLoad } from "../hosts/load-ui.tsx";
import { MoveControls, useReorder } from "./reorder-ui.tsx";
import { priorityLabel, queueParts, reorderOwners, slotQueue, withQueue, type QueueEntry, type QueuePart } from "./slot-queue.ts";
export { canReorder, queuedRows } from "./slot-queue.ts";
import type { Thread } from "../../state/types/thread.ts";
import { useFront } from "../../app/front.ts";

/** Every host's queue, from the one load poll (5 s; at once after a reorder). */
export function useSlotQueue(): QueueEntry[] {
  const load = useLoad();
  return useMemo(() => slotQueue(load), [load]);
}

export interface SlotRowArgs {
  /** "#2": the grip on the desktop, a plain label on the phone */
  lead: VNode;
  /** the reorder control's ref and its lift and drop class, for the row's root */
  attrs: { ref: (el: HTMLElement | null) => void; class: string };
}

interface Props {
  /** the whole queue (useSlotQueue) */
  queue: QueueEntry[];
  /** the queued threads the list shows (queuedRows); the queue's other threads are hidden by a filter or search */
  threads: Thread[];
  row(t: Thread, a: SlotRowArgs): ComponentChildren;
}

/** Moving without you while the owner orders the queue: the queue, host by host, with the reorder control on each row.
 *  Nothing appears here by itself: only the owner's press on "Reorder queue" opens it, and a poll changes the numbers in
 *  place, never the focus (the grip keeps it across a move: reorder-ui.tsx). */
export function QueueOrder(p: Props) {
  const shown = Object.fromEntries(p.threads.map((t) => [t.id, t]));
  if (!withQueue(p.queue, shown).length) return null;
  return (
    <div class="sq" data-mk="queue-order">
      {queueParts(p.queue).map((part) => (
        <Part key={part.host} part={part} shown={shown} row={p.row} />
      ))}
    </div>
  );
}

function Part({ part, shown, row }: { part: QueuePart; shown: Record<string, Thread>; row: Props["row"] }) {
  const { phone } = useFront();
  const api = useApi();
  const rows = withQueue(part.entries, shown);
  const threads = rows.filter((r) => r.thread);
  const ids = threads.map((r) => r.entry.owner);
  const all = part.entries.filter((e) => !e.priority).map((e) => e.owner);
  const load = useLoad();
  const send = async (_next: string[], from: number, to: number): Promise<string | null> => {
    const owners = reorderOwners(all, ids, from, to);
    const pri = part.entries.filter((e) => e.priority).map((e) => ({ owner: e.owner, kind: e.kind, priority: true }));
    const kinds = new Map(part.entries.map((e) => [e.owner, e.kind]));
    const host = load.find((h) => h.host === part.host)?.hostId; // the queue's own host, as its load was read
    if (!host) return "This host reports no install id, so its queue cannot be reordered from here";
    // Shown on this device first; the receipt (the host's queue as it is now) or the next poll corrects it.
    patchSlots(api, part.host, (s) => ({ ...s, waiting: [...pri, ...owners.map((o) => ({ owner: o, kind: kinds.get(o) ?? "" }))] }));
    const r = await api.command(host, "host.slotOrder", undefined, { owners });
    const queue = r.ok ? slotsOf(r.result) : null;
    if (queue) patchSlots(api, part.host, queue);
    refreshLoad(api);
    return r.ok ? null : (r.error ?? "The order did not change");
  };
  const ro = useReorder(ids, send);
  // Decision 0029 S2: why the next job of this host waits, on both fronts (a row's line is cut at its end).
  const why = load.find((h) => h.host === part.host)?.slots?.why; // V0.163: in percent of the host
  let i = 0;
  if (!rows.length) return null;
  return (
    <div class="sqh" data-host={part.host}>
      {part.label && <div class={phone ? "sqhn m" : "sqhn"}>{part.label}</div>}
      {why && <div class={phone ? "sqwhy m" : "sqwhy"}>The next waits: {why}</div>}
      {ro.err && (
        <div class="sqerr" role="alert">
          {ro.err}
        </div>
      )}
      {rows.map((r) => {
        if (!r.thread)
          return (
            // The deploy's or the updater's tests go ahead of every thread (V0.86 (1)); nobody moves them.
            <div key={r.entry.owner} class={phone ? "sqp m" : "sqp"} data-owner={r.entry.owner} title="Fyr's own tests go first and cannot be moved">
              <span class="sqn pin">#{r.entry.pos}</span>
              <span class="ell">{priorityLabel(r.entry)}</span>
              <span class="sqk">first</span>
            </div>
          );
        const k = i++;
        const t = r.thread;
        const name = t.title || "Untitled";
        const place = `#${r.entry.pos}`;
        const g = ro.grip(k, name);
        const lead =
          phone || ids.length < 2 ? (
            <span class="sqn" aria-label={`Place ${r.entry.pos} in the queue`}>
              {place}
            </span>
          ) : (
            // Desktop: the place is the grip (drag, or Alt+↑/↓); a press on it does not open the thread.
            <span {...g} class="sqn grip" onClick={(e: MouseEvent) => e.stopPropagation()}>
              {place}
            </span>
          );
        const ra = ro.row(k);
        // Phone: a row here swipes, so the order changes with ↑, ↓ and the handle beside it (reorder-ui.tsx); the row
        // and its controls move as one, so the wrapper is what the drag measures.
        if (phone)
          return (
            <div key={t.id} class={`sqmv ${ra.class}`} ref={ra.ref} data-id={t.id}>
              <div class="sqrow">{row(t, { lead, attrs: { ref: () => {}, class: "" } })}</div>
              {ids.length > 1 && <MoveControls ro={ro} i={k} name={name} />}
            </div>
          );
        return row(t, { lead, attrs: ra });
      })}
    </div>
  );
}

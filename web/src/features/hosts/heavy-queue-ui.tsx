// V0.heavy-queue: the host's one queue of heavy jobs on both fronts. One list (HeavyQueueList) in the host's load card
// (the desktop rail's card, the phone's load sheet), the thread header's card (HeavyEntryCard, under the chip in
// thread-load-ui.tsx), and the row's words (ThreadHeavy). Run now and Cancel are the owner's, and only a press acts: a new poll changes the words and the
// order in place, never the focus, and a list that changes under a pressed Cancel keeps its confirm on the same thread.

// It imports nothing of load-ui.tsx (which draws the list): the caller passes `refresh`, the load poll's "read now".

import { useEffect, useState } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import { entryText, hostQueue, waits, type HeavyEntry } from "./heavy-queue.ts";
import type { HostLoad } from "./host-load.ts";
import { move } from "../inbox/reorder.ts";
import { useUnd } from "./undeclared-ctx.tsx";
import { Button, cx } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";

/** The row's line for a thread's heavy job (desktop and phone share the row). */
export function ThreadHeavy({ e, at }: { e: HeavyEntry; at: number }) {
  return (
    <span class={`tslot hq-${e.state}`} title={e.why ? `${entryText(e, at)}: ${e.why}` : entryText(e, at)}>
      {entryText(e, at)}
    </span>
  );
}

/** Run now and Cancel on one waiting job. Cancel asks once more in place (its own press turns it into "Cancel job?"
 *  for a few seconds), because the agent is told its command did not run. */
export function Actions({ h, e, small, refresh }: { h: HostLoad; e: HeavyEntry; small?: boolean; refresh(): void }) {
  const api = useApi();
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    if (!confirm) return;
    const t = setTimeout(() => setConfirm(false), 4000);
    return () => clearTimeout(t);
  }, [confirm]);
  if (!waits(e) || e.priority) return null;
  const act = async (action: "front" | "cancel") => {
    if (!h.hostId) {
      setErr("This host reports no install id, so its queue cannot be changed from here");
      return;
    }
    setBusy(true);
    setErr(null);
    const r = await api.command(h.hostId, "host.heavyQueue", undefined, { thread: e.thread, action });
    setBusy(false);
    setConfirm(false);
    if (!r.ok) setErr(r.error ?? "The queue did not change");
    refresh();
  };
  const cls = small ? "btn sm" : "btn";
  return (
    <span class="hq-acts">
      <Button size={small ? "sm" : undefined} class={cls} disabled={busy || (e.place === 1 && !!e.front)} title="Move it first. It still waits until the host has room and memory is safe." onClick={() => void act("front")}>
        Run now
      </Button>
      <Button variant={confirm ? "danger" : "default"} size={small ? "sm" : undefined} class={cx(cls, confirm && "danger")} disabled={busy} title="Drop it from the queue; the agent is told it did not run" onClick={() => (confirm ? void act("cancel") : setConfirm(true))}>
        {confirm ? "Cancel job?" : "Cancel"}
      </Button>
      {err && (
        <span class="hq-err" role="alert">
          {err}
        </span>
      )}
    </span>
  );
}

/** The host's queue, in its one order: the waiting jobs with their place, state, reason and estimate, then the ones that
 *  run, are paused or run undeclared. Shared by the desktop rail's click-to-open popover, the phone's load sheet, and
 *  the thread header. When `actions` is true, each movable waiting job exposes Reorder (↑/↓ when 2+ wait), Run now, and Cancel. */
export function HeavyQueueList({
  h,
  actions,
  refresh,
  onReorder,
}: {
  h: HostLoad;
  actions: boolean;
  refresh(): void;
  /** V0.ux-inbox-vocabulary-queue: reorder the host's movable waiting thread IDs (calls host.slotOrder). */
  onReorder?(owners: string[]): Promise<string | null>;
}) {
  const und = useUnd();
  const [reordering, setReordering] = useState(false);
  const [orderErr, setOrderErr] = useState<string | null>(null);
  const q = hostQueue(h);
  if (!q.length) return null;
  const at = und.now();
  const movable = q.filter((x) => waits(x) && !x.priority).map((x) => x.thread);
  const moveBy = async (from: number, to: number) => {
    if (!onReorder || reordering || to < 0 || to >= movable.length || from === to) return;
    setReordering(true);
    setOrderErr(null);
    const err = await onReorder(move(movable, from, to));
    setReordering(false);
    if (err) setOrderErr(err);
  };
  return (
    <section class="hq" aria-label="Heavy-job queue">
      <div class="hq-h">Heavy-job queue</div>
      {orderErr && (
        <div class="hq-err" role="alert">
          {orderErr}
        </div>
      )}
      <ol class="hq-l">
        {q.map((e) => {
          const l = e.priority ? { title: "Fyr's own tests" } : und.lookup(e.thread);
          const mi = movable.indexOf(e.thread);
          const canMove = actions && !!onReorder && mi >= 0 && movable.length > 1;
          return (
            <li key={e.thread} class={`hq-r hq-${e.state}`} data-thread={e.thread}>
              <span class="hq-n mono">{e.place ? `#${e.place}` : "·"}</span>
              <span class="hq-b">
                <span class="hq-t ell">
                  {l.title}
                  {e.front && <small class="hq-f"> · moved first</small>}
                </span>
                <span class="hq-s ell">{entryText(e, at)}</span>
                {e.why && waits(e) && <span class="hq-w ell">{e.why}</span>}
              </span>
              {actions && (
                <span class="hq-ctrls">
                  {canMove && (
                    <span class="hq-ord" role="group" aria-label={`Reorder ${l.title}`}>
                      <Button size="sm" class="btn sm hq-mv" disabled={reordering || mi === 0} aria-label={`Move ${l.title} earlier`} title="Move earlier in queue" onClick={() => void moveBy(mi, mi - 1)}>
                        ↑
                      </Button>
                      <Button size="sm" class="btn sm hq-mv" disabled={reordering || mi === movable.length - 1} aria-label={`Move ${l.title} later`} title="Move later in queue" onClick={() => void moveBy(mi, mi + 1)}>
                        ↓
                      </Button>
                    </span>
                  )}
                  <Actions h={h} e={e} small refresh={refresh} />
                </span>
              )}
            </li>
          );
        })}
      </ol>
    </section>
  );
}

/** A thread's job in full, for the thread header's card or sheet: its line, why it waits and, while it waits, Run now
 *  and Cancel. */
export function HeavyEntryCard({ h, e, at, refresh }: { h: HostLoad; e: HeavyEntry; at: number; refresh(): void }) {
  const { phone } = useFront();
  return (
    <div class={`hqpop${phone ? " phone" : ""}`}>
      <p class="hq-s">{entryText(e, at)}</p>
      {e.why && (
        <p class="hq-w">
          {waits(e) ? "Waits: " : ""}
          {e.why}
        </p>
      )}
      {waits(e) && !e.priority && <p class="hq-w">Run now moves it first; it still waits until the host has room and memory is safe.</p>}
      <Actions h={h} e={e} refresh={refresh} />
    </div>
  );
}

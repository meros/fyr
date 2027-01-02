// The phone's inbox row (V0.native-feel): swipes (right settles, left snoozes), long press, selection, the host note.

import { haptic } from "../app/native.ts";
import { springAway, springTo, x3d } from "../ui/motion-ui.tsx";
import { addSample, releaseVelocity, type Sample, SNAP_SPRING } from "../ui/motion.ts";
import { type VNode } from "preact";
import { memo } from "preact/compat";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Thread } from "../state/types/thread.ts";
import { StateIcon } from "../ui/icons.tsx";
import { stateLine } from "../features/inbox/rows.ts";
import { LONG_PRESS_MS, idle, longPressCancelled, swipeAvail, swipeArmed, swipeEnd, swipeMove, swipeOffset, swipeStart, type Swipe, type SwipeAvail } from "../ui/gesture.ts";
import { ThreadRow, rowClockEqual, type RowDensity } from "../features/inbox/row-ui.tsx";
import type { Api } from "../api/contract.ts";
import { rowKey, rowSection } from "../features/inbox/inbox-order.ts";
import { GUEST_TEXT, type GuestWhy } from "../features/inbox/selection.ts";
import type { CommandsSlice, InboxSlice, ListState, ShellNav } from "../app/shell-context.tsx";
import { goalDoneText } from "../features/goals/goals.ts";

/** V0.54, V0.170: an offline host says so on a row, in words (it is state). Which host a row is on is its mark at the
 *  title's start (row-ui.tsx), as on the desktop, so the words for an online host are gone. */
function MHost({ t }: { t: Thread }) {
  return t.hostOffline ? <><b class="m-off">{t.host || "host"} offline</b> · </> : null;
}

type MRowProps = {
  t: Thread;
  density: RowDensity;
  /** V0.137: the queue's "#2" */
  lead?: VNode;
  /** V0.workspace-section: see ThreadRowProps */
  ws?: string;
  leads?: boolean;
  line?: string;
  now: number;
  selecting: boolean;
  picked: boolean;
  /** V0.192: why the row is drawn although the filters hide it */
  guest?: GuestWhy;
  /** the shell's slices as they are now: the handlers read them when they run, so a row that did not re-render acts on
   *  the current screen, picks and actions */
  live: { readonly current: RowLive };
  api?: Pick<Api, "load">;
};

/** What a row's handlers read when they run (useLive in the screen that draws the list). */
export type RowLive = { nav: ShellNav; list: ListState } & Pick<CommandsSlice, "commands" | "actions">;

/** What a row of the list draws from the shell's slices. V0.app-state-renders: only these, so a row re-renders when its
 *  thread, the clock, selection mode, its pick or its guest note changes, not on every update of the app. */
export function mrowProps(p: { now: number; list: ListState; inbox: Pick<InboxSlice["inbox"], "guest"> }, live: { readonly current: RowLive }, t: Thread, api?: Pick<Api, "load">): Omit<MRowProps, "t" | "density" | "lead" | "ws" | "line"> {
  // V0.109: no row is marked here. The phone shows the inbox or one thread, never both, so there is no open thread
  // beside the list for a mark to follow; the desktop marks the open thread's row (app.tsx, selection.ts).
  return { now: p.now, selecting: p.list.selecting, picked: p.list.picked.has(t.id), guest: p.inbox.guest?.id === t.id ? p.inbox.guest.why : undefined, live, api };
}

/** A row with swipes (right settles, left snoozes), long press (actions) and selection. V0.native-feel: the row follows
 *  the finger without a render, a flick commits, and it leaves or returns on a spring that starts at the finger's speed. */
export const MRow = memo(
  function MRow({ t, density, lead: own, now, selecting, picked, guest, live, ws, leads, line }: MRowProps) {
  const avail: SwipeAvail = useMemo(() => swipeAvail(t), [t]);
  const availRef = useRef(avail);
  availRef.current = avail;
  const swRef = useRef<Swipe>(idle);
  const [under, setUnderState] = useState<{ dir: 1 | -1; armed: boolean } | null>(null);
  const underRef = useRef(under);
  const [moving, setMoving] = useState(false);
  const [hint, setHint] = useState<{ text: string; seq: number } | null>(null);
  const hintTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const hintSeq = useRef(0);
  const rowRef = useRef<HTMLDivElement>(null);
  const boxRef = useRef<HTMLDivElement>(null);
  const samples = useRef<Sample[]>([]);
  const leaving = useRef<{ timer: ReturnType<typeof setTimeout> } | null>(null);
  const lp = useRef<{ timer: ReturnType<typeof setTimeout> | null; x: number; y: number; fired: boolean }>({ timer: null, x: 0, y: 0, fired: false });
  const suppressClick = useRef(false);
  const unmounted = useRef(false);

  const setUnder = (u: { dir: 1 | -1; armed: boolean } | null) => {
    const c = underRef.current;
    if (c?.dir === u?.dir && c?.armed === u?.armed) return;
    if (u?.armed && !c?.armed) haptic(); // the tick that says "let go now"
    underRef.current = u;
    setUnderState(u);
  };
  /** The row under the finger: a style write per move, a render only when what is under it changes. */
  const paint = (s: Swipe) => {
    swRef.current = s;
    const el = rowRef.current;
    if (!el) return;
    const off = swipeOffset(s, availRef.current);
    el.style.transform = off ? x3d(off) : "";
    setUnder(off ? { dir: off > 0 ? 1 : -1, armed: swipeArmed(s, el.offsetWidth, availRef.current) } : null);
  };
  const clearLp = () => {
    if (lp.current.timer) clearTimeout(lp.current.timer);
    lp.current.timer = null;
  };
  const clearHint = () => {
    if (hintTimer.current) clearTimeout(hintTimer.current);
    hintTimer.current = null;
  };
  /** A row that flew off is shown again: its thread changed section while the row stayed mounted (the list's hold,
   *  an undo), or nothing happened to it at all (a refused command). */
  const comeBack = () => {
    const l = leaving.current;
    if (!l) return;
    leaving.current = null;
    clearTimeout(l.timer);
    if (unmounted.current) return;
    if (rowRef.current) rowRef.current.style.transform = "";
    setUnder(null);
  };
  useLayoutEffect(comeBack, [t.attention.section]);
  useEffect(
    () => () => {
      unmounted.current = true;
      clearLp();
      clearHint();
      if (leaving.current) {
        clearTimeout(leaving.current.timer);
        leaving.current = null;
      }
    },
    [],
  );

  const onDown = (e: PointerEvent) => {
    if (leaving.current || (e.pointerType === "mouse" && e.button !== 0)) return;
    if ((e.target as Element | null)?.closest("button, .rneed")) return;
    rowRef.current?.getAnimations().forEach((a) => a.cancel());
    const p = live.current;
    // V0.goals-client: a goal's row has no swipe: settle and snooze are for one thread.
    swRef.current = p.list.selecting || t.goal ? idle : swipeStart(e.clientX, e.clientY);
    samples.current = [];
    lp.current = { timer: null, x: e.clientX, y: e.clientY, fired: false };
    if (!p.list.selecting) {
      lp.current.timer = setTimeout(() => {
        lp.current.fired = true;
        suppressClick.current = true;
        paint(idle);
        haptic();
        const q = live.current;
        q.nav.go({ ...q.nav.at, sheet: { kind: "actions", ids: [t.id] } });
      }, LONG_PRESS_MS);
    }
  };
  const onMove = (e: PointerEvent) => {
    if (lp.current.timer && longPressCancelled(lp.current.x, lp.current.y, e.clientX, e.clientY)) clearLp();
    const cur = swRef.current;
    const next = swipeMove(cur, e.clientX, e.clientY);
    if (next.phase === "swipe" && cur.phase !== "swipe") {
      clearLp();
      setMoving(true);
      try {
        rowRef.current?.setPointerCapture(e.pointerId);
      } catch {
        /* capture unsupported */
      }
    }
    if (next.phase === "swipe") {
      samples.current = addSample(samples.current, e.timeStamp, e.clientX);
      paint(next);
    } else swRef.current = next;
  };
  /** Back to rest from where the finger left it; what is under the row stays until the row covers it. */
  const snapBack = (from: number, v: number) => {
    const el = rowRef.current;
    const a = el && from ? springTo(el, from, 0, v, SNAP_SPRING, x3d) : null;
    if (el && !a) el.style.transform = "";
    const done = () => {
      if (!unmounted.current) setUnder(null);
    };
    if (a) a.finished.then(done, done);
    else done();
  };
  /** The row flies off in its direction and the thread settles. V0.list-motion (5): the list then lets the row leave
   *  as every row leaves: it tucks into the Settled band when that is in view, else fades, while the rows under it close
   *  the gap on the list spring. Its height is never animated. */
  const flyOff = (from: number, v: number, then: () => void) => {
    const el = rowRef.current;
    const fly = el && springAway(el, from, el.offsetWidth + 24, Math.max(v, 0), x3d);
    if (!el || !fly) {
      then();
      if (el) el.style.transform = "";
      setUnder(null);
      return;
    }
    const go = () => {
      if (unmounted.current) return;
      leaving.current = { timer: setTimeout(comeBack, 4000) };
      then();
    };
    fly.finished.then(go, go);
  };
  const onUp = (e: PointerEvent) => {
    clearLp();
    const cur = swRef.current;
    swRef.current = idle;
    if (cur.phase !== "swipe") return;
    setMoving(false);
    suppressClick.current = true;
    const el = rowRef.current;
    const off = swipeOffset(cur, avail);
    const v = releaseVelocity(samples.current, e.timeStamp);
    const r = swipeEnd(cur, el?.offsetWidth ?? 390, avail, v);
    if (r.kind === "settle") {
      haptic("firm");
      flyOff(off, v, () => live.current.actions.settle([t.id]));
      return;
    }
    snapBack(off, r.kind === "none" && !r.reason ? v : 0);
    const p = live.current;
    if (r.kind === "snooze") (haptic(), p.nav.go({ ...p.nav.at, sheet: { kind: "snooze", ids: [t.id] } }));
    else if (r.reason) {
      clearHint();
      setHint({ text: r.reason, seq: ++hintSeq.current });
      hintTimer.current = setTimeout(() => {
        hintTimer.current = null;
        setHint(null);
      }, 1400);
    }
  };
  const onCancel = () => {
    clearLp();
    const cur = swRef.current;
    swRef.current = idle;
    setMoving(false);
    snapBack(swipeOffset(cur, avail), 0);
  };
  const onClick = () => {
    if (suppressClick.current) {
      suppressClick.current = false;
      return;
    }
    const p = live.current;
    if (p.list.selecting) {
      if (t.goal) return p.commands.notify("A workspace is not selected with threads. Unfold it to pick its own.");
      const n = new Set(p.list.picked);
      if (n.has(t.id)) n.delete(t.id);
      else n.add(t.id);
      p.list.setPicked(n);
      return;
    }
    p.nav.go({ screen: { name: "thread", id: t.id }, sheet: null });
  };

  const side = under ? (under.dir > 0 ? avail.right : avail.left) : null;
  const lead = selecting && !t.goal ? <i class={`m-ck${picked ? " on" : ""}`} /> : own;
  const pre = t.hostOffline ? <MHost t={t} /> : undefined;
  const body = <ThreadRow t={t} now={now} density={density} lead={lead} pre={pre} guest={guest} ws={ws} leads={leads} line={line} />;
  return (
    <div ref={boxRef} class={`m-swp${picked ? " picked" : ""}${moving ? " moving" : ""}`} data-mk={`row:${rowKey(t)}`} data-sec={rowSection(t)}>
      {under && side && (
        <div class={`m-under ${under.dir > 0 ? "l" : "r"} ${!side.ok ? "no" : under.dir > 0 ? "set" : "snz"}${under.armed ? " armed" : ""}`}>
          {side.ok && under.dir > 0 && <StateIcon state="settled" size={16} />}
          <span class="ell">{side.label}</span>
          {side.ok && under.dir < 0 && <StateIcon state="snoozed" size={16} />}
        </div>
      )}
      {hint && <div key={hint.seq} class="m-under l no show">{hint.text}</div>}
      <div
        ref={rowRef}
        data-id={rowKey(t)}
        class="m-mv"
        onPointerDown={onDown}
        onPointerMove={onMove}
        onPointerUp={onUp}
        onPointerCancel={onCancel}
        onClick={onClick}
        onContextMenu={(e) => e.preventDefault()}
        role="button"
        aria-label={`${t.goal ? `Workspace: ${t.title}, ${[line ?? t.attention.reason, goalDoneText(t.goal)].filter(Boolean).join(", ")}` : `${leads ? (ws ? `Lead: ${t.title}` : "Lead") : t.title}, ${stateLine(t)}`}${guest ? `, ${GUEST_TEXT[guest].tag}` : ""}`}
      >
        {body}
      </div>
    </div>
  );
}, (a, b) =>
  a.t === b.t &&
  a.density === b.density &&
  a.lead === b.lead &&
  a.ws === b.ws &&
  a.leads === b.leads &&
  a.line === b.line &&
  a.selecting === b.selecting &&
  a.picked === b.picked &&
  a.guest === b.guest &&
  a.live === b.live &&
  a.api === b.api &&
  rowClockEqual(a.t, a.density, a.now, b.now, a.api),
);

// ---- search ----

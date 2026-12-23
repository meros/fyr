// The conversation: paced entries, folds, messages and their delivery line (V0.33, V0.41), on desktop and phone.
import { copySource, copyToClipboard } from "../../ui/copy.ts";
import { Boundary, CrashProbe, crashProbe } from "../../app/boundary.tsx";
import { useApi } from "../../api/api-context.ts";
import { useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { createContext } from "preact";
import { memo } from "preact/compat";
import { reducedMotion, useEnterExit } from "../../ui/motion-ui.tsx";
import type { FyrEvent } from "../../state/types/events.ts";
import type { Reads, Thread } from "../../state/types/thread.ts";
import { conversationCache, entryOf, pace, type Entry, deliveryLabel, type Item } from "./conversation.ts";
import { renderMarkdown } from "./markdown.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { clockTime, duration } from "../../ui/format.ts";
import { dividerLine, rungDone } from "./handover.ts";
import { ref } from "../../api/hostfeed.ts";
import { profilesOf } from "../hosts/hosts.ts";
import type { HostId } from "../../state/hostid.ts";
import { ProfilesContext } from "../hosts/host-pick-ui.tsx";
import { FromThreadMessage, useDirectory } from "../projects/project-ui.tsx";
import { SentAttachments } from "./attach-ui.tsx";
import type { ComponentChildren } from "preact";
import { PreviewCardView, openMarkdownImage } from "./preview-ui.tsx";
import { openFileLink, useFileLinks } from "./file-view-ui.tsx";
import { HumanizedThreads, openThreadLink, ThreadText, useThreadLinks } from "./thread-links-ui.tsx";
import type { PreviewCard } from "./previews.ts";
import { NextSteps, ProseCommand, RunCardAt, RunCards } from "./runcard-ui.tsx";
import { liveWaitRunKey } from "./failure-words.ts";
import { cardShows, cardsKey, placeCards, requests, splitProse, waitingRequests } from "./runcard.ts";
import { rowDetail, rowState } from "../inbox/rows.ts";
import { catchUp, goneByScroll, lookedAt, lookedLabel, type CatchUp, type CatchUpGone } from "../inbox/catch-up.ts";
import { applyScrollLayout, captureBackfillAnchor, createScrollStick, resetScrollStick, syncStickOnScroll } from "./scroll-stick.ts";
import { JUMP_EVENT, LAND, leftAt, looseKey, newSince, pickStop, stopsOf, type JumpAsk, type Placed, type StopKind } from "../../app/jumps.ts";
import { type SendArgs } from "./composer.tsx";
import { TONE_ICON, HostContext, useToolDetails, RunMark, ToolCard, QuietLine, CopyPre, ThreadIdContext } from "./tool-calls-ui.tsx";
import { Button, CopyButton, cx, Disclosure } from "../../ui/index.ts";
import { TASK_ICON } from "./activity-bar-ui.tsx";
import { SentComments } from "./diff-comments-ui.tsx";
import { Chevron } from "../../ui/Glyphs.tsx";


/** SPEC 0.5 V0.33: what a message's Cancel and Send again do. */
interface DeliveryActions {
  cancel(messageId: string): Promise<unknown>;
  resend(args: SendArgs): Promise<unknown>;
  /** decision 0048: when the thread's session reads a message sent during a turn */
  reads?: Reads;
}
const DeliveryCtx = createContext<DeliveryActions | null>(null);

/** V0.catch-up: when this front last left each thread with its end in view, in ms. Held for the page's life only:
 *  across reloads and fronts the host's seen mark (view.seenAt) says when the owner looked. */
const LEFT_AT = new Map<string, number>();


/** LRU of incremental conversation builders keyed by threadId so switching back to a recent thread reuses its
 *  already-folded Items without re-parsing all 400 events from scratch. */
const CONV_CACHE_MAX = 8;
const convCaches = new Map<string, ReturnType<typeof conversationCache>>();
function cacheForThread(threadId: string): ReturnType<typeof conversationCache> {
  let c = convCaches.get(threadId);
  if (c) {
    convCaches.delete(threadId);
    convCaches.set(threadId, c);
    return c;
  }
  c = conversationCache();
  convCaches.set(threadId, c);
  if (convCaches.size > CONV_CACHE_MAX) convCaches.delete(convCaches.keys().next().value!);
  return c;
}

/** Initial number of newest entries mounted synchronously on thread open; older entries backfill after the switch
 *  settles (or immediately on scroll-up / jump) so opening a 400-event thread paints the bottom viewport immediately. */
const TAIL_INITIAL = 24;
const TAIL_BACKFILL_DELAY_MS = 120;
const TAIL_STEP = 160;

export const Conversation = memo(function Conversation({ events, onAtEnd, threadId, onEarlier, cwd, delivery, outbox, host, strip, cards, now }: { events: FyrEvent[] | undefined; outbox?: string[]; /** the server-adjusted clock, for "38 min ago" */ now?: number; onAtEnd(b: boolean): void; threadId: string; onEarlier?: () => unknown; cwd?: string; delivery?: DeliveryActions; host?: HostId; strip?: ComponentChildren; cards?: { t: Thread; onRun(action: string, args?: Record<string, unknown>): unknown } }) {
  const details = useToolDetails();
  const api = useApi();
  const outKey = outbox ? outbox.join(",") : null;
  // V0.event-store: one builder per thread (kept across recent revisits); a live event at the end feeds only itself.
  const build = useMemo(() => cacheForThread(threadId), [threadId]);
  const all = useMemo(() => build(events ?? [], { details, cwd, host, urls: api, outbox: outKey === null ? undefined : outKey ? outKey.split(",") : [] }), [api, build, events, details, cwd, host, outKey]);
  // V0.33: messages the agent has not read stand after "Agent is here".
  // V0.run-cards-in-conversation: a Run card stands where the agent asked, on desktop and phone.
  const openCards = cards ? requests(cards.t).filter((o) => cardShows(o, cards.t.runs)).map((o) => o.id).join("\n") : "";
  // V0.error-voice, one fact one line: while the thread waits on the provider, the status line above the composer says
  // it with the time; the run end that stopped is not said again above it.
  const sent = useMemo(() => all.filter((i) => !(i.kind === "user" && i.pending)), [all]);
  const liveWait = cards ? liveWaitRunKey(sent, cards.t) : null;
  const [items, pending, looseCards] = useMemo(() => {
    const placed = placeCards(liveWait ? sent.filter((i) => i.key !== liveWait) : sent, openCards ? openCards.split("\n") : []);
    return [placed.items, all.filter((i) => i.kind === "user" && i.pending), placed.loose] as const;
  }, [all, sent, liveWait, openCards]);
  const followCards = cards ? cardsKey(cards.t) : "";
  // V0.scroll-to-bottom: away from the end, an arrow takes you back there (desktop and phone).
  const [away, setAway] = useState(false);
  const previews = useMemo(() => items.flatMap((it) => (it.kind === "preview" ? [it.card] : [])), [items]);
  // V0.41: outcome at full weight, the work quiet and folded.
  // V0.runs-fold: while the owner is away from the end, a message they may be reading does not fold under them; it does
  // once they are back at the end.
  const drawn = useRef<{ id: string; keys: Set<string> }>({ id: threadId, keys: new Set() });
  const keep = useMemo(() => (away && drawn.current.id === threadId ? drawn.current.keys : undefined), [away, threadId]);
  const entries = useMemo(() => pace(items, { details, keep }), [items, details, keep]);
  drawn.current = { id: threadId, keys: new Set(entries.flatMap((e) => (e.kind === "item" && e.item.kind === "assistant" ? [e.key] : []))) };
  // Progressive tail-first mounting: render the newest entries on frame 1 so thread switch paints immediately,
  // then backfill older entries across animation frames while preserving scroll position.
  const [tail, setTail] = useState<{ id: string; count: number }>(() => ({ id: threadId, count: TAIL_INITIAL }));
  const visibleCount = tail.id === threadId ? tail.count : TAIL_INITIAL;
  const startIdx = entries.length > visibleCount ? entries.length - visibleCount : 0;
  const visibleEntries = useMemo(() => (startIdx > 0 ? entries.slice(startIdx) : entries), [entries, startIdx]);
  const scrollState = useRef(createScrollStick());
  useEffect(() => {
    if (startIdx <= 0) return;
    const isInitial = visibleCount === TAIL_INITIAL;
    let raf: number | null = null;
    const step = () => {
      raf = requestAnimationFrame(() => {
        raf = null;
        if (startIdxRef.current <= 0) return;
        const el = ref.current;
        if (el) captureBackfillAnchor(scrollState.current, el);
        setTail((cur) => {
          const curCount = cur.id === threadId ? cur.count : TAIL_INITIAL;
          if (curCount >= entries.length) return cur;
          const nextCount = curCount + TAIL_STEP >= entries.length ? Infinity : curCount + TAIL_STEP;
          return { id: threadId, count: nextCount };
        });
      });
    };
    const timer = isInitial ? setTimeout(step, TAIL_BACKFILL_DELAY_MS) : null;
    if (!isInitial) step();
    return () => {
      if (timer !== null) clearTimeout(timer);
      if (raf !== null) cancelAnimationFrame(raf);
    };
  }, [startIdx, visibleCount, threadId, entries.length]);
  const ref = useRef<HTMLDivElement>(null);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
  // V0.conversation-jumps: the stops (the owner's messages, the Run cards that wait for him), where the owner left the
  // end (for "3 new" on the arrow), the stop a jump just marked, and which jumps have somewhere to go.
  const waitKey = cards ? waitingRequests(cards.t).map((o) => o.id).join("\n") : "";
  const stops = useMemo(() => {
    const waiting = new Set(waitKey ? waitKey.split("\n") : []);
    return new Map(stopsOf(entries, pending, looseCards, waiting).map((s) => [s.key, s.kind]));
  }, [entries, pending, looseCards, waitKey]);
  const startIdxRef = useRef(startIdx);
  startIdxRef.current = startIdx;
  const threadIdRef = useRef(threadId);
  threadIdRef.current = threadId;
  const itemsNow = useRef(items);
  itemsNow.current = items;
  const [mark, setMark] = useState<string | null>(null);
  const [hit, setHit] = useState<string | null>(null);
  const landed = useRef<string | null>(null);
  const [can, setCan] = useState({ prev: false, next: false, own: false, needs: 0 });
  // V0.catch-up: the owner's last look, taken once when the thread opens (the seen mark moves while they read), and
  // why the block went away. It goes by itself; nothing it does takes the focus.
  const t = cards?.t;
  const seenAt = t?.view?.seenAt;
  // eslint-disable-next-line react-hooks/exhaustive-deps -- the look is the one before this opening: a later seen mark is this visit's
  const since = useMemo(() => lookedAt(seenAt, LEFT_AT.get(threadId)), [threadId]);
  const [gone, setGone] = useState<CatchUpGone | null>(null);
  const wasAway = useRef(false);
  const docked = !!t && (t.decisions.length > 0 || waitingRequests(t).length > 0);
  const cu = useMemo(
    () => (t && !gone ? catchUp({ items, changes: t.changes, move: t.attention.section === "needs" ? moveOf(t) : null, docked, since }) : null),
    [t, gone, items, docked, since],
  );
  const cuFrom = useRef<string | null>(null);
  cuFrom.current = cu?.from ?? null;
  // The block is decided when the conversation first loads: shown then, or not at all this visit. One that is empty later
  // (the owner wrote, which is a look) is gone, so a message that arrives afterwards never makes it appear by itself.
  const decided = useRef<string | null>(null);
  useLayoutEffect(() => {
    if (events === undefined || gone) return;
    const first = decided.current !== threadId;
    decided.current = threadId;
    if (!cu) setGone(first ? "none" : "sent");
  }, [events, cu, threadId, gone]);

  /** The stops as drawn, in the content's coordinates, and the visible part of it. */
  const measure = (el: HTMLElement, box = el.getBoundingClientRect()) => {
    const placed: Placed[] = [...el.querySelectorAll<HTMLElement>("[data-stop]")].map((x) => {
      const r = x.getBoundingClientRect();
      return { key: x.dataset.jk ?? "", kind: x.dataset.stop as StopKind, top: r.top - box.top + el.scrollTop, bottom: r.bottom - box.top + el.scrollTop };
    });
    return { placed, view: { top: el.scrollTop, bottom: el.scrollTop + el.clientHeight } };
  };

  const checkRaf = useRef<number | null>(null);
  const check = () => {
    if (checkRaf.current !== null) {
      cancelAnimationFrame(checkRaf.current);
      checkRaf.current = null;
    }
    const el = ref.current;
    if (!el) return;
    const atEnd = syncStickOnScroll(scrollState.current, el);
    setAway(!atEnd);
    onAtEnd(atEnd);
    setMark((m) => (atEnd ? null : m ?? leftAt(itemsNow.current)));
    // V0.catch-up: the block goes once the owner read through what arrived or scrolled past where it starts.
    if (!atEnd) wasAway.current = true;
    const f = cuFrom.current ? el.querySelector<HTMLElement>(`[data-ck="${CSS.escape(cuFrom.current)}"]`) : null;
    const box = f || !atEnd ? el.getBoundingClientRect() : null;
    const fromTop = f && box ? f.getBoundingClientRect().top - box.top + el.scrollTop : null;
    const g = goneByScroll({ atEnd, wasAway: wasAway.current, viewTop: el.scrollTop, fromTop });
    if (g) setGone((x) => x ?? g);
    if (atEnd) return;
    // If the user scrolls upward while older entries are still deferred, mount the full conversation immediately.
    if (startIdxRef.current > 0 && el.scrollTop < 600) {
      captureBackfillAnchor(scrollState.current, el);
      setTail({ id: threadIdRef.current, count: Infinity });
    }
    const { placed, view } = measure(el, box!);
    const n = {
      prev: !!pickStop(placed, "own", -1, view, landed.current),
      next: !!pickStop(placed, "own", 1, view, landed.current),
      own: placed.some((s) => s.kind === "own"),
      needs: placed.filter((s) => s.kind === "needs").length,
    };
    // A scroll calls this on every frame: a new object only when something changed, so nothing redraws for nothing.
    setCan((c) => (c.prev === n.prev && c.next === n.next && c.own === n.own && c.needs === n.needs ? c : n));
  };
  const checkRef = useRef(check);
  checkRef.current = check;
  const scheduleCheck = () => {
    if (checkRaf.current !== null) return;
    checkRaf.current = requestAnimationFrame(() => {
      checkRaf.current = null;
      checkRef.current();
    });
  };
  // V0.catch-up-scroll-race: keep stick in sync with scroll events immediately so an already-queued
  // tail-backfill rAF, ResizeObserver, or layout effect cannot yank scrollTop back to 1e9 before check() runs.
  const onScroll = () => {
    const el = ref.current;
    if (el) syncStickOnScroll(scrollState.current, el);
    scheduleCheck();
  };
  useEffect(
    () => () => {
      if (checkRaf.current !== null) cancelAnimationFrame(checkRaf.current);
    },
    [],
  );

  // The fold a jump opened, and what runs once it is drawn open.
  const [opened, setOpened] = useState<string | null>(null);
  const afterOpen = useRef<(() => void) | null>(null);
  useLayoutEffect(() => {
    const fn = afterOpen.current;
    afterOpen.current = null;
    if (opened) fn?.();
  }, [opened]);

  const pendingJumpRef = useRef<(() => void) | null>(null);
  useLayoutEffect(() => {
    if (startIdx === 0 && pendingJumpRef.current) {
      const fn = pendingJumpRef.current;
      pendingJumpRef.current = null;
      fn();
    }
  }, [startIdx]);

  const jump = ({ kind, dir }: JumpAsk) => {
    if (startIdx > 0) {
      pendingJumpRef.current = () => jumpNow.current({ kind, dir });
      setTail({ id: threadId, count: Infinity });
      return;
    }
    const el = ref.current;
    if (!el) return;
    const { placed, view } = measure(el);
    const key = pickStop(placed, kind, dir, view, landed.current, kind === "needs");
    const s = key && placed.find((x) => x.key === key);
    if (!s) return;
    landed.current = s.key;
    scrollState.current.stick = false;
    el.scrollTo({ top: Math.max(0, s.top - LAND), behavior: reducedMotion() ? "auto" : "smooth" });
    setHit(s.key);
    check(); // a stop already in view moves nothing, so no scroll event says where the next jump goes
  };
  /** V0.catch-up: Where you left off: the first message that arrived since the look, at the top of the view and marked. */
  const toFrom = () => {
    if (startIdx > 0) {
      pendingJumpRef.current = () => toFromNow.current();
      setTail({ id: threadId, count: Infinity });
      return;
    }
    const el = ref.current;
    const key = cu?.from;
    // V0.runs-fold: the fold that holds it opens first, so the owner lands on the message, not on a line that hides it.
    const holder = key ? entryOf(entries, key) : undefined;
    if (holder?.kind === "fold" && opened !== holder.key) {
      afterOpen.current = () => toFromNow.current();
      setOpened(holder.key);
      return;
    }
    const f = key ? el?.querySelector<HTMLElement>(`[data-ck="${CSS.escape(key)}"]`) : null;
    if (!el || !f || !key) return;
    scrollState.current.stick = false;
    el.scrollTo({ top: Math.max(0, f.getBoundingClientRect().top - el.getBoundingClientRect().top + el.scrollTop - LAND), behavior: reducedMotion() ? "auto" : "smooth" });
    setHit(key);
    setGone("jumped");
  };
  const jumpNow = useRef(jump);
  jumpNow.current = jump;
  const toFromNow = useRef(toFrom);
  toFromNow.current = toFrom;

  useEffect(() => {
    // The mark is brief: long enough to find it, gone before it is noise.
    if (!hit) return;
    const t = setTimeout(() => setHit(null), 1600);
    return () => clearTimeout(t);
  }, [hit]);

  useEffect(() => {
    // Desktop keys (app-keyboard.tsx); the phone has no keyboard and uses the buttons.
    const on = (e: Event) => jumpNow.current((e as CustomEvent<JumpAsk>).detail);
    window.addEventListener(JUMP_EVENT, on);
    return () => window.removeEventListener(JUMP_EVENT, on);
  }, []);

  const fresh = mark === null ? 0 : newSince(items, mark);

  const toEnd = () => {
    const el = ref.current;
    if (!el) return;
    scrollState.current.stick = true;
    setAway(false);
    setMark(null);
    el.scrollTo({ top: el.scrollHeight, behavior: reducedMotion() ? "auto" : "smooth" });
  };

  useLayoutEffect(() => {
    const state = scrollState.current;
    resetScrollStick(state);
    setAway(false);
    setMark(null);
    setHit(null);
    setGone(null);
    setOpened(null);
    setLoadingEarlier(false);
    wasAway.current = false;
    landed.current = null;
    // V0.catch-up: leaving with the end in view is a look at everything there was.
    return () => {
      if (state.stick) LEFT_AT.set(threadId, Date.now());
    };
  }, [threadId]);

  /* eslint-disable react-hooks/exhaustive-deps -- follows new content (all), a new thread, backfill growth or new cards; onAtEnd is the parent's callback, which only updates the seen-tracker through a setter */
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    // V0.38: at the bottom, follow new content without reading the layout first (a read forces a
    // layout of the whole conversation on every update); away from the bottom, preserve scroll offset when backfilling.
    if (applyScrollLayout(scrollState.current, el)) {
      setAway(false);
      onAtEnd(true);
    }
  }, [all, threadId, followCards, startIdx]);
  /* eslint-enable react-hooks/exhaustive-deps */

  /* eslint-disable react-hooks/exhaustive-deps -- one ResizeObserver for the view's life; the check it keeps reads the element and refs, and the onAtEnd it calls updates the seen-tracker through a setter */
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      if (scrollState.current.stick) {
        el.scrollTop = 1e9;
        return;
      }
      checkRef.current();
    });
    ro.observe(el);
    // The content grows after the first paint (late markdown, images, folded work): follow it while at the bottom.
    if (el.firstElementChild) ro.observe(el.firstElementChild);
    return () => ro.disconnect();
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */

  // V0.34: Copy on code blocks inside rendered markdown (their buttons are plain HTML).
  const onCodeCopy = async (e: MouseEvent) => {
    const b = (e.target as Element | null)?.closest?.("[data-cpy]") as HTMLButtonElement | null;
    if (!b) return;
    e.stopPropagation();
    const code = b.parentElement?.querySelector("pre")?.textContent ?? "";
    if (await copyToClipboard(copySource({ kind: "block", text: code }))) {
      b.textContent = "Copied";
      setTimeout(() => (b.textContent = "Copy"), 1200);
    }
  };
  return (
    <ThreadIdContext.Provider value={threadId}>
    <HostContext.Provider value={host}>
    <RunCards.Provider value={cards ?? null}>
    <div class="convo" data-thread={threadId} ref={ref} onScroll={onScroll} onClick={onCodeCopy}>
      {cu && (
        <div class="cv-cu">
          <CatchUpBlock cu={cu} since={since} now={now ?? Date.now()} onFrom={toFrom} onClose={() => setGone("closed")} />
        </div>
      )}
      <div class="convo-in">
        {/* V0.75 (2), #64: the filmstrip scrolls with the conversation, so a thread without previews has no empty band */}
        {strip && <div class="cv-strip">{strip}</div>}
        {events === undefined && (
          <div class="skel-conv" role="status" aria-label="Loading messages">
            <div class="skel-msg"><span class="skel-bar w75" /><span class="skel-bar w55" /></div>
            <div class="skel-msg own"><span class="skel-bar w50" /></div>
            <div class="skel-msg"><span class="skel-bar w85" /><span class="skel-bar w65" /><span class="skel-bar w40" /></div>
          </div>
        )}
        {events !== undefined && items.length === 0 && pending.length === 0 && <div class="sys">No messages yet.</div>}
        {onEarlier && events && events.length > 0 && (
          <Button
            variant="ghost"
            class={cx("btn ghost earlier", loadingEarlier && "busy")}
            disabled={loadingEarlier}
            aria-busy={loadingEarlier || undefined}
            onClick={() => {
              if (loadingEarlier) return;
              setLoadingEarlier(true);
              void Promise.resolve(onEarlier()).finally(() => setLoadingEarlier(false));
            }}
          >
            {loadingEarlier ? "Loading earlier messages…" : "Show earlier messages"}
          </Button>
        )}
        {crashProbe() && (
          <Boundary name="This message">
            <CrashProbe />
          </Boundary>
        )}
        <DeliveryCtx.Provider value={delivery ?? null}>
          {looseCards.map((id) => (
            <Boundary key={`card-${id}`} name="This command">
              <div class={`cv out${hit === looseKey(id) ? " cv-hit" : ""}`} {...stopAttrs(looseKey(id), stops.get(looseKey(id)))}>
                <RunCardAt id={id} />
              </div>
            </Boundary>
          ))}
          {visibleEntries.map((en) => (
            <Boundary key={en.key} name="This message">
              <EntryView en={en} previews={previews} stop={stops.get(en.key)} hit={inEntry(en, hit)} from={inEntry(en, cu?.from)} opened={opened === en.key} />
            </Boundary>
          ))}
          {/* V0.next-step-chips: the optional next steps, under the newest message */}
          <Boundary name="The next steps">
            <NextSteps />
          </Boundary>
          {/* V0.message-before-start: a new thread's first message waits alone (the start may wait for the machine); no line above nothing */}
          {pending.length > 0 && items.length > 0 && (
            <div class="here" role="separator" aria-label="The agent has read everything above this line">
              <span>Agent is here</span>
            </div>
          )}
          {pending.map((it) => (
            <Boundary key={it.key} name="This message">
              <div class={`cv out own${hit === it.key ? " cv-hit" : ""}`} {...stopAttrs(it.key, stops.get(it.key))}>
                <ItemView it={it} previews={previews} />
              </div>
            </Boundary>
          ))}
        </DeliveryCtx.Provider>
      </div>
      {away && (
        <div class="cv-end">
          <JumpBar can={can} fresh={fresh} onJump={jump} onEnd={toEnd} />
        </div>
      )}
    </div>
    </RunCards.Provider>
    </HostContext.Provider>
    </ThreadIdContext.Provider>
  );
});

/** V0.33: the quiet delivery word under a message, with Cancel while it waits and Send again once it is gone. */
function DeliveryLine({ it }: { it: Extract<Item, { kind: "user" }> }) {
  const acts = useContext(DeliveryCtx);
  const [busy, setBusy] = useState<null | "cancel" | "resend">(null);
  const word = deliveryLabel(it, acts?.reads);
  if (!word) return null;
  const gone = it.delivery === "cancelled" || it.delivery === "lost";
  return (
    <div class={`dl${it.from ? " from" : ""}`}>
      <span title={it.delivery === "accepted" ? "The agent has this message and reads it when its current step ends; it can no longer be taken back" : undefined}>
        {busy === "cancel" ? "Cancelling…" : busy === "resend" ? "Sending…" : word}
      </span>
      {it.delivery === "queued" && it.id && acts && (
        <button
          class="dlb"
          disabled={busy !== null}
          aria-busy={busy === "cancel" || undefined}
          title="Take this message back before the agent reads it"
          onClick={async () => {
            if (busy !== null) return;
            setBusy("cancel");
            try {
              await acts.cancel(it.id!);
            } finally {
              setBusy(null);
            }
          }}
        >
          Cancel
        </button>
      )}
      {gone && !it.from && acts && (
        <button
          class="dlb"
          disabled={busy !== null}
          aria-busy={busy === "resend" || undefined}
          onClick={async () => {
            if (busy !== null) return;
            setBusy("resend");
            try {
              await acts.resend(it.attachments.length ? { text: it.text, attachments: it.attachments.map((a) => a.id) } : { text: it.text });
            } finally {
              setBusy(null);
            }
          }}
        >
          {busy === "resend" ? "Sending…" : "Send again"}
        </button>
      )}
    </div>
  );
}


export function JumpBar({ can, fresh, onJump, onEnd }: { can: { prev: boolean; next: boolean; own: boolean; needs: number }; fresh: number; onJump(a: JumpAsk): void; onEnd(): void }) {
  const ref = useRef<HTMLDivElement>(null);
  useEnterExit(ref, "bar");
  return (
    <div ref={ref} class="cv-jb">
      {/* V0.conversation-jumps: the next card that waits for the owner, the owner's previous and next message, then
          the end with what arrived since he left it. One bar on desktop and phone; the phone's targets are 44 px (phone.css, touch size). */}
      {can.needs > 0 && (
        <button type="button" class="cv-jn" aria-label={`The next card that waits for you (${can.needs})`} title="The next card that waits for you (w)" onClick={() => onJump({ kind: "needs", dir: 1 })}>
          Your move{can.needs > 1 ? ` · ${can.needs}` : ""}
        </button>
      )}
      {can.own && (
        <div class="cv-jp" role="group" aria-label="Your messages">
          <button type="button" class="cv-jo" disabled={!can.prev} aria-label="Your previous message" title="Your previous message ([)" onClick={() => onJump({ kind: "own", dir: -1 })}>
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m18 15-6-6-6 6" /></svg>
          </button>
          <button type="button" class="cv-jo" disabled={!can.next} aria-label="Your next message" title="Your next message (])" onClick={() => onJump({ kind: "own", dir: 1 })}>
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg>
          </button>
        </div>
      )}
      <button type="button" class={`cv-endb${fresh ? " new" : ""}`} aria-label={fresh ? `Scroll to the newest message, ${fresh} new` : "Scroll to the newest message"} title="Scroll to the newest message" onClick={onEnd}>
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 5v14" /><path d="m19 12-7 7-7-7" /></svg>
        {fresh > 0 && <span class="cv-new">{fresh} new</span>}
      </button>
    </div>
  );
}

/**
 * V0.catch-up: what changed since the owner last looked, at the top of the conversation: what the thread asks of them
 * (never over a card in the dock, which says it itself), what the agent last said, the news, and the jump to where they left off.
 * The same block on the desktop and the phone; the phone's controls are 44 px (phone.css, touch size).
 */
export function CatchUpBlock({ cu, since, now, onFrom, onClose }: { cu: CatchUp; since: number; now: number; onFrom(): void; onClose(): void }) {
  const ref = useRef<HTMLElement>(null);
  useEnterExit(ref, "drop");
  return (
    <section ref={ref} class="cu" aria-label="Since you last looked">
      <div class="cu-h">
        <span class="cu-t">Since you looked</span>
        <span class="cu-at">{lookedLabel(since, now)}</span>
        <button type="button" class="cu-x" aria-label="Hide what changed since you looked" title="Hide" onClick={onClose}>
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12" /></svg>
        </button>
      </div>
      {cu.asks && (
        <p class="cu-r cu-ask">
          <span class="cu-k">Your move</span>
          <span class="cu-v">{cu.asks}</span>
        </p>
      )}
      {cu.last && (
        <p class="cu-r">
          <span class="cu-k">Last said</span>
          <span class="cu-v cu-one"><HumanizedThreads text={cu.last} unknown="another thread" /></span>
        </p>
      )}
      <p class="cu-r">
        <span class="cu-k">Changed</span>
        <span class="cu-v">{cu.changed.join(" · ")}</span>
      </p>
      {cu.from && (
        <button type="button" class="cu-b" onClick={onFrom}>
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 19V5" /><path d="m5 12 7-7 7 7" /></svg>
          Where you left off
        </button>
      )}
    </section>
  );
}

/** V0.conversation-jumps: a stop's wrapper names its kind and key, so a jump finds it where it is drawn. */
function stopAttrs(key: string, kind: StopKind | undefined) {
  return kind ? { "data-stop": kind, "data-jk": key } : {};
}

/** What the row says of a thread that needs the owner: "Run · Make the old cluster read-only". */
const moveOf = (t: Thread) => [rowState(t), rowDetail(t)].filter(Boolean).join(" · ");

/** The key, when the entry shows that item or holds it in its fold. */
const inEntry = (en: Entry, key: string | null | undefined): string | undefined => (key && entryOf([en], key) ? key : undefined);

function sameEntry(a: Entry, b: Entry): boolean {
  if (a === b) return true;
  if (a.kind !== b.kind || a.key !== b.key) return false;
  if (a.kind === "item" && b.kind === "item") return a.item === b.item && a.role === b.role;
  if (a.kind === "fold" && b.kind === "fold") {
    if (a.text !== b.text || a.steps !== b.steps || a.failed !== b.failed || a.running !== b.running || a.tone !== b.tone || a.durationMs !== b.durationMs || a.items.length !== b.items.length) return false;
    for (let i = 0; i < a.items.length; i++) if (a.items[i] !== b.items[i]) return false;
    return true;
  }
  return false;
}

/** V0.41: one paced entry. Memoized over immutable Item/ToolCall identity so streaming updates only render the changed entry. */
const EntryView = memo(
  function EntryView({ en, previews, stop, hit, from, opened }: { en: Entry; previews: PreviewCard[]; stop?: StopKind; /** the item a jump just marked, here or in this fold */ hit?: string; from?: string; opened?: boolean }) {
    if (en.kind === "fold") return <Fold en={en} previews={previews} hit={hit} from={from} opened={opened} />;
    const cls = en.role === "outcome" ? (en.item.kind === "user" ? "out own" : "out") : en.role === "end" ? "end" : "proc";
    const hasCp = en.item.kind === "assistant" && !en.item.quiet;
    return (
      <div class={`cv ${cls}${hasCp ? " has-cp" : ""}${hit ? " cv-hit" : ""}`} {...stopAttrs(en.key, stop)} {...(from ? { "data-ck": en.key } : {})}>
        <ItemView it={en.item} previews={previews} process={en.role === "process"} />
      </div>
    );
  },
  (a, b) =>
    sameEntry(a.en, b.en) &&
    a.stop === b.stop &&
    a.hit === b.hit &&
    a.from === b.from &&
    a.opened === b.opened &&
    (a.en.kind !== "item" || a.en.item.kind !== "preview" || a.previews === b.previews),
);


/** V0.41: the agent's steps between two outcomes as one quiet line; a tap shows every step in order. */
function Fold({ en, previews, hit, from, opened }: { en: Extract<Entry, { kind: "fold" }>; previews: PreviewCard[]; hit?: string; from?: string; opened?: boolean }) {
  // The owner's own press wins over the jump that opened it.
  const [pressed, setOpen] = useState<boolean | null>(null);
  const open = pressed ?? !!opened;
  const time = en.durationMs !== null ? duration(en.durationMs) : "";
  // Closed, the line stands for the first new message in it (V0.catch-up); open, that message does.
  return (
    <div class="cv proc" {...(from && !open ? { "data-ck": from } : {})}>
      <Disclosure
        variant="row"
        chevron={false}
        open={open}
        onToggle={setOpen}
        class={`foldw${open ? " open" : ""}${hit && !open ? " cv-hit" : ""}`}
        triggerClass={`tl fold${en.tone === "recovered" ? " rec" : ""}`}
        bodyClass="foldb"
        data-keys="self"
        title={en.text}
        summary={
          <>
            <StateIcon state={TONE_ICON[en.tone]} size={12} />
            <span class="tlt ell">
              <HumanizedThreads text={en.text} unknown="another thread" />
              {en.failed > 0 && <b class="tlerr"> · {en.failed} failed</b>}
            </span>
            <span class="d">
              <span class="fst">
                {time ? `${en.steps} steps · ` : ""}
              </span>
              {time} <span class={`chev${open ? " open" : ""}`} aria-hidden="true"><Chevron /></span>
            </span>
          </>
        }
      >
        {en.items.map((it) => (
          <div class={`cv proc${hit === it.key ? " cv-hit" : ""}`} key={it.key} {...(from === it.key ? { "data-ck": it.key } : {})}>
            <ItemView it={it} previews={previews} process />
          </div>
        ))}
      </Disclosure>
    </div>
  );
}

function ItemView({ it, previews, process }: { it: Item; previews: PreviewCard[]; process?: boolean }) {
  const host = useContext(HostContext);
  switch (it.kind) {
    case "runcard":
      return <RunCardAt id={it.action} />;
    case "user": {
      // V0.33: unread messages are dimmed; a cancelled or lost one is struck through.
      const cls = it.pending ? " pend" : it.delivery === "cancelled" || it.delivery === "lost" ? " gone" : "";
      if (it.from === "view")
        // V0.37: a press in the live view, with the View tag.
        return (
          <div class={`youw${cls}`}>
            <div class="you prose vmsg vchip" title="Pressed in the live view">
              <span class="vk">View</span>
              {it.text}
            </div>
            <DeliveryLine it={it} />
          </div>
        );
      if (it.from)
        return (
          <div class={`youw from${cls}`}>
            <FromThreadMessage fromId={it.from} text={it.text}>
              {it.attachments.length > 0 && <SentAttachments items={it.attachments} host={host} />}
            </FromThreadMessage>
            <DeliveryLine it={it} />
          </div>
        );
      return (
        <div class={`youw${cls}`}>
          <div class="you prose">
            {/* V0.diff-line-comments: a message of diff comments shows each comment with its quoted lines folded */}
            <SentComments text={it.text} />
            {it.attachments.length > 0 && <SentAttachments items={it.attachments} host={host} />}
            {it.images > 0 && !it.attachments.length && (
              <span class="imgchip">
                {it.images} {it.images === 1 ? "image" : "images"}
              </span>
            )}
          </div>
          <DeliveryLine it={it} />
        </div>
      );
    }
    case "assistant":
      if (it.quiet) return <QuietLine icon="seen" line={it.text.split("\n").find((x) => x.trim()) ?? ""} full={it.text} />;
      return (
        <div class={`msgw${process ? " proc" : ""}`}>
          {/* V0.149 (8): a command the message asks the owner to run is a card (Copy only), never a block that scrolls */}
          {splitProse(it.text).map((part, i) =>
            part.kind === "cmd" ? <ProseCommand key={i} text={part.text} /> : <Prose key={i} text={part.text} host={host} />,
          )}
          <CopyButton text={copySource({ kind: "message", text: it.text })} ariaLabel="Copy message" size="xs" class="cpy msgcp" />
        </div>
      );
    case "tools":
      return <ToolCard calls={it.calls} />;
    case "run":
      return <RunMark it={it} />;
    case "effect":
      return <QuietLine icon={it.ok ? "settled" : "failed"} line={it.line} full={`${it.action}\n\n${it.text}`} fail={!it.ok} />;
    case "note":
      return <QuietLine icon="seen" line={`Fyr: ${it.line}`} full={it.text} />;
    case "undeclared":
      return <QuietLine icon="seen" line={it.line} full={it.text} und />; // V0.164 (N9)
    case "preview":
      return <PreviewCardView card={it.card} all={previews} />;
    case "task":
      return <QuietLine icon={it.started ? "working" : TASK_ICON[it.status] ?? "settled"} line={it.text} full={it.full} fail={it.status === "failed"} />;
    case "answer":
      // V0.ask-cancel: a cancelled card says so, and its questions are one tap away.
      return it.cancelled ? <QuietLine icon="seen" line="Question cancelled" full={it.text} /> : <QuietLine icon="settled" line={`Answered: ${it.text}`} />;
    case "handover":
      return <HandoverDivider it={it} />;
    case "milestone":
      return <MilestoneLine it={it} />;
  }
}

/** V0.thread-milestones: one line for what happened to the work, in ink (not the muted work lines), with its whole text one press away. */
function MilestoneLine({ it }: { it: Extract<Item, { kind: "milestone" }> }) {
  const more = !!it.full && it.full.trim() !== it.line.trim();
  return (
    <Disclosure
      variant="row"
      chevron={false}
      expandable={more}
      class={`mst ${it.tone}`}
      triggerClass={`msth${more ? " click" : ""}`}
      summary={
        <>
          <StateIcon state={it.tone === "fail" ? "failed" : it.tone === "ok" ? "settled" : "seen"} size={14} />
          <span class="ell">{more ? <HumanizedThreads text={it.line} /> : <ThreadText text={it.line} />}</span>
        </>
      }
    >
      {it.full && <CopyPre cls="qlx" text={it.full} />}
    </Disclosure>
  );
}

/** V0.45, V0.trans-host-handover: "Handed over from Claude to Claude (acme) · 17:20", and cross-host link when moved between hosts. */
function HandoverDivider({ it }: { it: Extract<Item, { kind: "handover" }> }) {
  const profiles = profilesOf({ hostId: useContext(HostContext) }, useContext(ProfilesContext)); // the thread's host's
  const dir = useDirectory();
  const link = it.toHostId && it.toThread
    ? { ref: ref(it.toHostId, it.toThread), label: `Open on ${it.toHost || "target"} →` }
    : it.fromHostId && it.fromThread
      ? { ref: ref(it.fromHostId, it.fromThread), label: `View source on ${it.fromHost || "source"}` }
      : null;
  return (
    <div class="hodiv" role="separator">
      <span class="hot">
        <span>{dividerLine(it, profiles, clockTime(it.atIso), it.until ? clockTime(it.until) : undefined)}</span>
        <small title={it.note}>
          {rungDone(it.rung)}
          {it.note ? ` · ${it.note}` : ""}
        </small>
        {link && (
          <button type="button" class="ho-linkbtn" onClick={() => dir.openThread(link.ref)}>
            {link.label}
          </button>
        )}
      </span>
    </div>
  );
}


/** A message's prose: its markdown, an image that opens in the viewer, the file paths its host has as links
 *  (V0.message-links-files), and known Fyr thread ids as human-readable links (V0.message-links-threads). Memoized so
 *  unchanged prose blocks never re-run useFileLinks or re-diff. */
const Prose = memo(function Prose({ text, host }: { text: string; host: HostId | undefined }) {
  const api = useApi();
  const dir = useDirectory();
  const threadId = useContext(ThreadIdContext);
  const box = useRef<HTMLDivElement>(null);
  const html = renderMarkdown(text, host, api.attachmentUrl);
  useFileLinks(box, html, host, threadId);
  useThreadLinks(box, html, host);
  const openFile = (e: Event) => openFileLink(e, host, threadId, api.fileUrl);
  const openThread = (e: Event) => openThreadLink(e, dir.openThread);
  return (
    <div
      ref={box}
      class="cl prose md"
      onClick={(e) => {
        openMarkdownImage(e);
        openThread(e);
        openFile(e);
      }}
      onKeyDown={(e) => {
        openThread(e);
        openFile(e);
      }}
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
});

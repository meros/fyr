// V0.catch-up-scroll-race: scrolling up before a queued tail-backfill rAF or ResizeObserver
// must update stick synchronously so the backfill layout effect never yanks scrollTop back to 1e9.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { ApiContext } from "../src/api/api-context.ts";
import { Conversation } from "../src/features/thread/conversation-ui.tsx";
import type { FyrEvent } from "../src/state/types/events.ts";
import { withMount } from "./dom.ts";
import { goneByScroll } from "../src/features/inbox/catch-up.ts";
import {
  applyScrollLayout,
  captureBackfillAnchor,
  createScrollStick,
  isAtEnd,
  resetScrollStick,
  syncStickOnScroll,
  type ScrollMetrics,
} from "../src/features/thread/scroll-stick.ts";

test("V0.catch-up-scroll-race: scroll up before an already-queued backfill rAF preserves offset and dismisses catch-up", () => {
  const state = createScrollStick();
  // Thread opens pinned to the bottom of the initial 24-entry tail.
  const el: ScrollMetrics = { scrollHeight: 2000, clientHeight: 445, scrollTop: 1555 };
  let fromTop = 1400; // first new message sits near the bottom of the initial tail
  assert.equal(isAtEnd(el), true);

  // Frame queue: backfill step (rAF #1) is queued by the 120 ms timer before the scroll event.
  const rafs: (() => void)[] = [];
  rafs.push(() => {
    captureBackfillAnchor(state, el);
    // Prepend 18 older entries (+1800 px) and commit layout effect.
    const added = 1800;
    el.scrollHeight += added;
    fromTop += added;
    applyScrollLayout(state, el);
  });

  // User (or V0.catch-up) scrolls to the top; onScroll updates stick synchronously and queues check (rAF #2).
  el.scrollTop = 0;
  syncStickOnScroll(state, el);
  assert.equal(state.stick, false, "onScroll clears stick before any rAF runs");

  let gone: ReturnType<typeof goneByScroll> = null;
  rafs.push(() => {
    const atEnd = syncStickOnScroll(state, el);
    const wasAway = !atEnd;
    gone = goneByScroll({ atEnd, wasAway, viewTop: el.scrollTop, fromTop });
  });

  // Drain rAF #1 (backfill) then rAF #2 (check) in registration order.
  for (const fn of rafs) fn();

  assert.equal(el.scrollTop, 1800, "backfill preserves visual position instead of snapping to 1e9");
  assert.equal(isAtEnd(el), false);
  assert.equal(gone, "passed", "catch-up block dismisses after scrolling past where news starts");
});

test("V0.catch-up-scroll-race: ResizeObserver firing before deferred check() sees updated stick=false", () => {
  const state = createScrollStick();
  const el: ScrollMetrics = { scrollHeight: 2000, clientHeight: 445, scrollTop: 1555 };

  el.scrollTop = 0;
  syncStickOnScroll(state, el);

  // ResizeObserver fires before rAF check(): must not yank scrollTop back to 1e9.
  let checked = false;
  if (state.stick) el.scrollTop = 1e9;
  else checked = true;

  assert.equal(checked, true);
  assert.equal(el.scrollTop, 0);
});

test("V0.38: applyScrollLayout follows new content while stuck without reading scrollHeight", () => {
  const state = createScrollStick();
  let reads = 0;
  let top = 1555;
  const el: ScrollMetrics = {
    clientHeight: 445,
    get scrollHeight() {
      reads++;
      return 2400;
    },
    get scrollTop() {
      return top;
    },
    set scrollTop(v: number) {
      top = v;
    },
  };

  assert.equal(applyScrollLayout(state, el), true);
  assert.equal(top, 1e9);
  assert.equal(reads, 0, "pinned layout effect must not force a layout read");
});

test("resetScrollStick re-pins to bottom and drops any pending backfill anchor on thread switch", () => {
  const state = createScrollStick();
  const el: ScrollMetrics = { scrollHeight: 2000, clientHeight: 445, scrollTop: 200 };
  syncStickOnScroll(state, el);
  captureBackfillAnchor(state, el);
  assert.equal(state.stick, false);
  assert.equal(state.prevScrollBottom, 1800);

  resetScrollStick(state);
  assert.equal(state.stick, true);
  assert.equal(state.prevScrollBottom, null);
});

let seq = 0;
const said = (text: string) => ({ seq: ++seq, at: new Date(1_700_000_000_000 + seq * 1000).toISOString(), subject: "t", type: "user", data: { text } }) as unknown as FyrEvent;

test("the conversation's scroll event unsticks it at once: new content that lands before the next frame keeps the owner's place", () => {
  const events = [said("one"), said("two")];
  const conv = (evs: FyrEvent[]) => h(ApiContext.Provider, { value: {} as never }, h(Conversation, { events: evs, threadId: "t_1", onAtEnd: () => {} }));
  withMount(conv(events), (m) => {
    const el = m.one(".convo");
    assert.equal(el.scrollTop, 1e9, "a thread opens pinned to its end");
    // The owner scrolls up; no frame has run yet, so the deferred check has not either.
    Object.assign(el, { scrollHeight: 2000, clientHeight: 445, scrollTop: 300 });
    m.fire(el, "scroll", { bubbles: false });
    // A message arrives in the same frame: the layout effect that follows new content must not pull the view down.
    m.rerender(conv([...events, said("three")]));
    assert.equal(el.scrollTop, 300, "the view stays where the owner scrolled to");
  });
});

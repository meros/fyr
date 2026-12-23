// V0.catch-up-scroll-race: sticky-bottom scroll state for Conversation, kept in sync across
// scroll events, rAF-throttled checks, progressive tail backfill, and ResizeObserver callbacks.

export const AT_END_PX = 24;

export interface ScrollMetrics {
  scrollHeight: number;
  scrollTop: number;
  clientHeight: number;
}

/** Whether the scroller is within AT_END_PX of its bottom edge. */
export function isAtEnd(el: ScrollMetrics): boolean {
  return el.scrollHeight - el.scrollTop - el.clientHeight < AT_END_PX;
}

/** Mutable sticky-bottom state shared by onScroll, backfill steps, layout effects and ResizeObserver. */
export interface ScrollStick {
  stick: boolean;
  prevScrollBottom: number | null;
}

export function createScrollStick(): ScrollStick {
  return { stick: true, prevScrollBottom: null };
}

/** Reset for a newly opened thread: pinned to the bottom, no pending backfill anchor. */
export function resetScrollStick(state: ScrollStick): void {
  state.stick = true;
  state.prevScrollBottom = null;
}

/** Synchronous scroll handler update: keeps `stick` current immediately so an already-queued backfill rAF,
 *  ResizeObserver, or layout effect cannot yank scrollTop back to 1e9 before the deferred check() runs. */
export function syncStickOnScroll(state: ScrollStick, el: ScrollMetrics): boolean {
  const atEnd = isAtEnd(el);
  state.stick = atEnd;
  return atEnd;
}

/** Snapshot the distance from the bottom before prepending older entries during backfill, when away from the end. */
export function captureBackfillAnchor(state: ScrollStick, el: ScrollMetrics): void {
  if (!state.stick) state.prevScrollBottom = el.scrollHeight - el.scrollTop;
}

/** Apply post-render scroll position: follow bottom when stuck (without reading scrollHeight, V0.38),
 *  otherwise preserve the backfill anchor if one was captured. Returns true when pinned to the bottom. */
export function applyScrollLayout(state: ScrollStick, el: ScrollMetrics): boolean {
  if (state.stick) {
    el.scrollTop = 1e9;
    return true;
  }
  if (state.prevScrollBottom !== null) {
    el.scrollTop = Math.max(0, el.scrollHeight - state.prevScrollBottom);
    state.prevScrollBottom = null;
  }
  return false;
}

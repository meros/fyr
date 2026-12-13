// V0.fast-thread-switch: when the stream's waiting updates are applied (app-connection.tsx). Each flush re-renders
// lists over every thread, so on a busy host the flushes, once a frame, kept the main thread full, and a press on a
// row waited behind them: the frame after the click ran a flush before it drew the thread the owner asked for.
// Now the owner's press goes first: a flush waits OWNER_FIRST_MS after a press on the page or a key outside a text
// field, and the flushes come at most every STREAM_FLUSH_MS. No update waits longer than MAX_WAIT_MS, so a stream
// never stalls while the owner types or clicks on.

/** At most this often while the owner is here: ten renders a second, below what a person tells from live. */
export const STREAM_FLUSH_MS = 100;
/** How long a press holds the stream back: long enough for the switch to render and paint. */
export const OWNER_FIRST_MS = 300;
/** No update waits longer than this after it arrived. */
export const MAX_WAIT_MS = 1000;

export interface PaceState {
  /** when the last flush ran; 0 before the first */
  lastFlush: number;
  /** the owner's last press; 0 before the first */
  ownerAt: number;
  /** when the oldest waiting update arrived; 0 with nothing waiting */
  queuedAt: number;
}

/** How long to wait from `now` before the waiting updates are applied: 0 is at the next frame. */
export function flushDelay(p: PaceState, now: number): number {
  const want = Math.max(p.lastFlush + STREAM_FLUSH_MS, p.ownerAt + OWNER_FIRST_MS);
  const cap = p.queuedAt ? p.queuedAt + MAX_WAIT_MS : Infinity;
  return Math.max(0, Math.min(want, cap) - now);
}

/** Whether a key press is the owner's move on the page (j, k, Enter on a row) rather than typing in a field: typing
 *  does not hold the stream back. */
export function pressKey(target: EventTarget | null): boolean {
  const el = target as (Partial<HTMLElement> & { tagName?: string }) | null;
  if (!el || typeof el.tagName !== "string") return true;
  const tag = el.tagName.toUpperCase();
  return !(tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable);
}

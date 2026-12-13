// V0.fast-thread-switch: a thread that opens draws before the stream's waiting updates. Each flush (app-connection.tsx)
// re-renders the lists over every thread, so on a busy host the frame after a press on a row ran a flush before it drew
// the thread the owner asked for. When the open thread changes, the flushes wait OPEN_FIRST_MS, then go on once a frame
// as before; nothing else holds them back, so a press elsewhere or typing changes nothing.

/** How long an opening holds the stream back: long enough for the thread to render and paint. */
export const OPEN_FIRST_MS = 300;

let openedAt = 0;

/** The open thread changed (app-state.tsx, in the render that shows it): hold the stream back for a moment. */
export function threadOpened(now = Date.now()): void {
  openedAt = now;
}

/** How long to wait from `now` before the waiting updates are applied: 0 is at the next frame. */
export function flushDelay(now: number, opened = openedAt): number {
  return Math.max(0, opened + OPEN_FIRST_MS - now);
}

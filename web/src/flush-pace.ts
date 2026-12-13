// V0.fast-thread-switch: a thread that opens paints before the stream's waiting updates. Each flush (app-connection.tsx)
// re-renders the lists over every thread, so on a busy host the frame after a press on a row ran a flush before it
// painted the thread the owner asked for. Now the frame that paints an opening leaves the flush to the next frame: the
// stream is one frame later, only then. Nothing else holds it back.

let opened = false;

/** The open thread changed (app-state.tsx, in the render that shows it). */
export function threadOpened(): void {
  opened = true;
}

/** At a frame's flush: whether a thread opened since the last frame, so this frame paints it first. Asking clears it. */
export function takeOpened(): boolean {
  const o = opened;
  opened = false;
  return o;
}

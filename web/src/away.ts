// V0.idle-cpu: a window the owner is not in draws no motion. While the page is hidden or its window has no focus,
// <html data-away> pauses the looping CSS motion (base.css): a spinner, a state glyph or a pulse holds its frame and
// goes on from there when the owner comes back. An infinite animation on many rows kept an unattended window at about 40 %
// of a core, painting frames nobody saw. It only marks the root: it takes no focus and changes no text.

/** How often stream updates are applied while the owner is away (app-connection.tsx); once per frame otherwise.
 *  V0.idle-cpu-away: 5 s, not 1 s. Each flush rebuilds the lists over every thread; a busy host (several agents, a
 *  build) sends updates all the time, so 1 s meant a rebuild every second in a window nobody reads. The focus coming
 *  back draws what waited at once. */
export const AWAY_FLUSH_MS = 5000;

/** V0.idle-cpu-away: the machine load is read this often while the owner is away (load-ui.tsx), every 5 s otherwise;
 *  the focus coming back reads it at once. */
export const AWAY_POLL_MS = 30_000;

type Doc = Pick<Document, "hidden" | "hasFocus" | "addEventListener" | "removeEventListener"> & { documentElement: { dataset: DOMStringMap } };
type Win = Pick<Window, "addEventListener" | "removeEventListener">;

/** Whether the owner is away from this page: it is hidden, or its window does not have the focus. */
export function isAway(doc: Pick<Document, "hidden" | "hasFocus"> | undefined = typeof document === "undefined" ? undefined : document): boolean {
  if (!doc) return false;
  return doc.hidden || !doc.hasFocus();
}

/** Keeps `data-away` on the root in step with isAway; returns the function that stops it. */
export function installAway(doc: Doc = document, win: Win = window): () => void {
  const mark = () => {
    if (isAway(doc)) doc.documentElement.dataset.away = "";
    else delete doc.documentElement.dataset.away;
  };
  mark();
  // blur fires before the focus has moved, so the mark waits for the event to finish
  const later = () => setTimeout(mark, 0);
  win.addEventListener("focus", mark);
  win.addEventListener("blur", later);
  doc.addEventListener("visibilitychange", mark);
  return () => {
    win.removeEventListener("focus", mark);
    win.removeEventListener("blur", later);
    doc.removeEventListener("visibilitychange", mark);
  };
}

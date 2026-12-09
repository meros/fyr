// V0.idle-cpu: a window the owner is not in draws no motion. While the page is hidden or its window has no focus,
// <html data-away> pauses the looping CSS motion (base.css): a spinner, a state glyph or a pulse holds its frame and
// goes on from there when the owner comes back. An infinite animation on many rows kept an unattended window at about 40 %
// of a core, painting frames nobody saw. It only marks the root: it takes no focus and changes no text.

/** How often stream updates are applied while the owner is away (app-connection.tsx); once per frame otherwise. */
export const AWAY_FLUSH_MS = 1000;

type Doc = Pick<Document, "hidden" | "hasFocus" | "addEventListener" | "removeEventListener"> & { documentElement: { dataset: DOMStringMap } };
type Win = Pick<Window, "addEventListener" | "removeEventListener">;

/** Whether the owner is away from this page: it is hidden, or its window does not have the focus. */
export function isAway(doc: Pick<Document, "hidden" | "hasFocus">): boolean {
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

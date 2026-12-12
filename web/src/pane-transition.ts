// V0.refresh-2026: the thread pane fades in when the owner opens a thread from the list. A View Transition over the
// pane alone (refresh.css names it fyr-pane; the rest of the page does not animate). Only the owner's own press calls
// this: nothing that arrives from the host, an agent or a timer does (SPEC U26). Without the API, or under reduced
// motion, the update runs at once.

type Starter = (update: () => Promise<void>) => unknown;

/** True when a pane transition would play: the browser has the API and the owner has not asked for less motion. */
export function paneTransitionOn(doc: { startViewTransition?: unknown } | undefined, reduced: boolean): boolean {
  return !!doc && typeof doc.startViewTransition === "function" && !reduced;
}

/** Run `update` (a state change that swaps what the main pane shows) inside a View Transition when one can play.
 *  Preact renders after the state change, on its own schedule: the transition takes its new picture two frames later. */
export function paneTransition(update: () => void): void {
  const doc = typeof document === "undefined" ? undefined : (document as Document & { startViewTransition?: Starter });
  const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (!paneTransitionOn(doc, reduced)) return update();
  doc!.startViewTransition!(() => {
    update();
    return new Promise<void>((done) => requestAnimationFrame(() => requestAnimationFrame(() => done())));
  });
}

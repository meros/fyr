// V0.refresh-2026: the thread pane fades in when the owner opens a thread from the list. A View Transition over the
// pane alone (refresh.css names it fyr-pane; the rest of the page does not animate). Only the owner's own press calls
// this: nothing that arrives from the host, an agent or a timer does (SPEC U26). Without the API, or under reduced
// motion, the update runs at once.

type Starter = (update: () => Promise<void>) => unknown;

/** True when a pane transition would play: the browser has the API and the owner has not asked for less motion. */
export function paneTransitionOn(doc: { startViewTransition?: unknown } | undefined, reduced: boolean): boolean {
  return !!doc && typeof doc.startViewTransition === "function" && !reduced;
}

/** V0.fast-thread-switch: when the new picture is ready. Preact renders a state change in a microtask, so a task
 *  queued after it runs once the pane is drawn in the DOM. Not a frame: the browser draws no frame while a transition's
 *  update runs, so a wait for requestAnimationFrame held every switch until Chrome gave up on it, 4 s later. */
export function afterRender(): Promise<void> {
  return new Promise<void>((done) => setTimeout(done, 0));
}

/** Run `update` (a state change that swaps what the main pane shows) inside a View Transition when one can play.
 *  The transition takes its new picture once Preact has rendered the change (`afterRender`). */
export function paneTransition(update: () => void, doc: (Document & { startViewTransition?: Starter }) | undefined = typeof document === "undefined" ? undefined : document): void {
  const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (!paneTransitionOn(doc, reduced)) return update();
  doc!.startViewTransition!(() => {
    update();
    return afterRender();
  });
}

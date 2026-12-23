// Full screen for previews and the live view (SPEC 0.5 V0.165), on desktop and phone alike. The browser's Fullscreen
// API where it has one (desktop, Android Chrome); else, as on iPhone Safari and the iOS home-screen app, an in-app
// layer that covers the screen. Either way the layer is a history entry, so Back (the phone's back gesture) leaves it,
// and Escape leaves it too.

import { useLayoutEffect, useRef } from "preact/hooks";

function canFullscreen(): boolean {
  return typeof document !== "undefined" && !!document.fullscreenEnabled;
}

/**
 * V0.fullscreen-pending-holds-layout: a full-screen request still on its way. The browser may widen the window (and
 * report the media query change) before it sets document.fullscreenElement, so a hold that looked at that alone let
 * the front switch under a viewer that had just opened.
 */
let pending = 0;
/** Sent on document when a request settled without full screen. */
export const FS_SETTLED = "fyr:fullscreen-settled";

/** True while the browser is full screen, or a request for it has not settled yet. */
export function fullscreenHeld(): boolean {
  return pending > 0 || (typeof document !== "undefined" && !!document.fullscreenElement);
}

/** Ask for the browser's full screen on `el`; must run inside the press that asked for it. */
export function requestFullscreen(el: Element | null | undefined): void {
  if (!el || !canFullscreen() || document.fullscreenElement) return;
  const p = el.requestFullscreen?.({ navigationUI: "hide" });
  if (!p || typeof p.then !== "function") return;
  pending++;
  const done = () => {
    pending--;
    // A refused request changed nothing on screen, but the width may have moved meanwhile: let the front read it. Its
    // own event, not a fullscreenchange, which would close an open layer (useLayer).
    if (!document.fullscreenElement) document.dispatchEvent(new Event(FS_SETTLED));
  };
  p.then(done, done);
}

function exitFullscreen(): void {
  if (typeof document !== "undefined" && document.fullscreenElement) void document.exitFullscreen?.().catch?.(() => {});
}

let lastId = 0;
/** The full-screen layers whose entries lie at or under a history entry with this state. */
function fsIds(state: unknown): number[] {
  const v = state && typeof state === "object" ? (state as { fs?: unknown }).fs : undefined;
  return Array.isArray(v) ? (v as number[]) : [];
}

/**
 * A full-screen layer's life while `on`: one history entry (Back leaves), Escape leaves, and leaving the browser's
 * full screen (its own Escape, a system gesture) leaves. `onLeft` runs once the layer is gone. Returns leave(), for a
 * Close button.
 */
export function useLayer(on: boolean, onLeft: () => void): () => void {
  const pushed = useRef(false);
  const id = useRef(0);
  if (!id.current) id.current = ++lastId;
  const left = useRef(onLeft);
  left.current = onLeft;
  const leave = () => {
    exitFullscreen();
    if (pushed.current) {
      pushed.current = false;
      history.back(); // popstate ends it
    } else left.current();
  };
  const leaveRef = useRef(leave);
  leaveRef.current = leave;
  // A layout effect: the entry exists as soon as the layer shows, so an early Back leaves the layer, not the page.
  useLayoutEffect(() => {
    if (!on) return;
    if (!pushed.current) {
      history.pushState({ ...(history.state ?? {}), layer: true, fs: [...fsIds(history.state), id.current] }, "");
      pushed.current = true;
    }
    const onPop = () => {
      // Still on this layer's entry: something above it left (V0.dialogs-review (4): a Back layer over the full
      // screen, back-layer.ts), not the full screen.
      if (fsIds(history.state).includes(id.current)) return;
      pushed.current = false;
      exitFullscreen();
      left.current();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopImmediatePropagation();
      leaveRef.current();
    };
    const onFs = () => {
      if (!document.fullscreenElement) leaveRef.current();
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener("keydown", onKey, true);
    document.addEventListener("fullscreenchange", onFs);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener("keydown", onKey, true);
      document.removeEventListener("fullscreenchange", onFs);
    };
  }, [on]);
  return leave;
}

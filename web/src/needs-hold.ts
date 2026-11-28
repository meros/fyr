// V0.keeper-return-cards (3), U26: while the owner is in Your move, its rows keep arrival order, so a row that joins its
// context does not move the rows under the pointer or the finger; they regroup once the owner leaves the section. One
// signal for both fronts: a pointer inside the section holds it (a mouse while it hovers; a touch from its press to
// TOUCH_HOLD_MS after it lifts, since a finger does not hover).

import { useEffect, useState } from "preact/hooks";

export const TOUCH_HOLD_MS = 4000;

let held = false;
let timer: ReturnType<typeof setTimeout> | undefined;
const subs = new Set<(h: boolean) => void>();

function set(h: boolean): void {
  if (timer) clearTimeout(timer);
  timer = undefined;
  if (held === h) return;
  held = h;
  for (const f of subs) f(h);
}

/** Whether Your move is held now. */
export function needsHeld(): boolean {
  return held;
}

/** The props of the Your move section's element: they hold the order while the owner is in it. */
export function needsHoldProps(): Record<string, (e: PointerEvent) => void> {
  return {
    onPointerEnter: (e) => e.pointerType === "mouse" && set(true),
    onPointerLeave: (e) => e.pointerType === "mouse" && set(false),
    onPointerDown: (e) => e.pointerType !== "mouse" && set(true),
    onPointerUp: (e) => {
      if (e.pointerType === "mouse") return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => set(false), TOUCH_HOLD_MS);
    },
  };
}

/** The hold, as state that re-renders its reader. */
export function useNeedsHeld(): boolean {
  const [h, setH] = useState(held);
  useEffect(() => {
    subs.add(setH);
    setH(held);
    return () => void subs.delete(setH);
  }, []);
  return h;
}

/** Tests: drop the hold. */
export function resetNeedsHold(): void {
  set(false);
}

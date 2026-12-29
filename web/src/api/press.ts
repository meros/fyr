// V0.unlock-every-screen: the owner's press a write belongs to. A write is the owner's when it started within a few
// seconds of a press or a key; whose it is is settled when it starts, not when its refusal comes back, which on a slow
// link can be much later. One press can start several writes, one after another (a batch of merges): the batch takes the
// press when it starts and gives it to each (`withPress`). A write nobody pressed has none, and opens nothing (U26).

/** A press of the owner's. `declined`: its unlock was asked for and not given, so its other writes do not ask again. */
export interface Press {
  at: number;
  declined?: boolean;
}

/** The owner pressed or typed this long before a write at most, for the write to count as theirs. */
export const PRESS_FRESH_MS = 8_000;

let last: Press | null = null;
let given: { press: Press | null } | null = null;

/** The owner pressed: a pointer or a key on this page. */
export function notePress(at = Date.now()): void {
  last = { at };
}

/** For tests: nobody pressed yet. */
export function forgetPress(): void {
  last = null;
}

/** The newest press, whatever its age. */
export function newestPress(): Press | null {
  return last;
}

/** A press inside a frame of the page (an agent's view, a preview) reaches no listener here, but the browser counts it
 *  as the page's own too, for a few seconds. */
function pressedInFrame(): boolean {
  return typeof document !== "undefined" && document.activeElement?.tagName === "IFRAME" && navigator.userActivation?.isActive === true;
}

/** The press a write that starts now belongs to, or null when nobody pressed for it. */
export function currentPress(now = Date.now()): Press | null {
  if (given) return given.press;
  if (last && now - last.at <= PRESS_FRESH_MS) return last;
  if (pressedInFrame()) return (last = { at: now });
  return null;
}

/** Starts `fn` as part of `press`: every write it starts before it first waits belongs to it. */
export function withPress<T>(press: Press | null, fn: () => T): T {
  const was = given;
  given = { press };
  try {
    return fn();
  } finally {
    given = was;
  }
}

if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
  const mark = () => notePress();
  window.addEventListener("pointerdown", mark, { capture: true, passive: true });
  window.addEventListener("keydown", mark, { capture: true, passive: true });
}

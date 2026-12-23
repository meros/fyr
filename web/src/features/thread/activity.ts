// V0.no-interrupt: what the owner is doing with the page now, for anything that would act by itself (a reload, a
// move to another thread). The rule is no-interrupt.ts `ownerBusy`; this file reads the DOM for it.

import { ownerBusy } from "../../app/no-interrupt.ts";

/** Surfaces that hold owner work even outside modal roles (phone New thread / Project / Settings screens, active
 *  decision cards). V0.no-interrupt-hardening. */
export const BUSY_SELECTOR = "[role=dialog],[aria-modal=true],[data-fyr-busy]";

/** Events that count as owner interaction (keyboard, touch/pointer taps, and mobile IME/voice input). */
export const ACTIVITY_EVENTS = ["keydown", "pointerdown", "input"] as const;

export interface ActivityDoc {
  readonly activeElement: unknown;
  readonly visibilityState: string;
  querySelector(selector: string): unknown;
  addEventListener(type: string, listener: () => void, capture?: boolean): void;
  removeEventListener(type: string, listener: () => void, capture?: boolean): void;
}

export interface ActivityTimers {
  now(): number;
  setInterval(fn: () => void, ms: number): ReturnType<typeof setInterval>;
  clearInterval(id: ReturnType<typeof setInterval>): void;
}

const DEFAULT_TIMERS: ActivityTimers = {
  now: () => Date.now(),
  setInterval: (fn, ms) => setInterval(fn, ms),
  clearInterval: (id) => clearInterval(id),
};

function focusedFieldText(doc: ActivityDoc): string | null {
  const a = doc.activeElement as { tagName?: string; type?: string; value?: string } | null;
  if (!a) return null;
  if (a.tagName === "TEXTAREA") return a.value ?? null;
  if (a.tagName === "INPUT" && !["checkbox", "radio", "button", "submit", "reset", "hidden"].includes(a.type ?? "")) return a.value ?? null;
  return null;
}

/** Tracks owner interaction and busy state on `doc` (injectable for tests). */
export function createActivity(doc: ActivityDoc, timers: ActivityTimers = DEFAULT_TIMERS) {
  let lastActivity = 0;
  let pending = false;
  let pendingIv: ReturnType<typeof setInterval> | null = null;
  let pendingCheck: (() => void) | null = null;

  const onActivity = () => {
    lastActivity = timers.now();
  };
  for (const ev of ACTIVITY_EVENTS) doc.addEventListener(ev, onActivity, true);

  const lastKeyAt = (): number => lastActivity;

  const busyNow = (): boolean =>
    ownerBusy({
      hidden: doc.visibilityState === "hidden",
      dialogOpen: !!doc.querySelector(BUSY_SELECTOR),
      fieldText: focusedFieldText(doc),
      lastKeyAt: lastActivity,
      now: timers.now(),
    });

  /** Run `go` (a reload) once the owner is not busy: now, or at the first check every 2 s or on visibilitychange.
   *  A second call while one waits is dropped: the first reload serves both. */
  const whenIdle = (go: () => void): void => {
    if (pending) return;
    if (!busyNow()) return go();
    pending = true;
    const check = () => {
      if (busyNow()) return;
      pending = false;
      if (pendingIv !== null) timers.clearInterval(pendingIv);
      pendingIv = null;
      doc.removeEventListener("visibilitychange", check);
      pendingCheck = null;
      go();
    };
    pendingCheck = check;
    pendingIv = timers.setInterval(check, 2000);
    doc.addEventListener("visibilitychange", check);
  };

  const dispose = (): void => {
    for (const ev of ACTIVITY_EVENTS) doc.removeEventListener(ev, onActivity, true);
    if (pendingIv !== null) timers.clearInterval(pendingIv);
    pendingIv = null;
    if (pendingCheck) doc.removeEventListener("visibilitychange", pendingCheck);
    pendingCheck = null;
    pending = false;
  };

  return { lastKeyAt, busyNow, whenIdle, dispose };
}

const page = typeof document !== "undefined" ? createActivity(document) : null;

/** When the owner last interacted with this page via key, pointer/touch or input (0: never). */
export function lastKeyAt(): number {
  return page ? page.lastKeyAt() : 0;
}

/** The owner is busy with the page now: a dialog/form/card is open, the focused field holds text, or they interacted lately. */
export function busyNow(): boolean {
  return page ? page.busyNow() : false;
}

/** Run `go` (a reload) once the owner is not busy: now, or at the first check every 2 s or on visibilitychange.
 *  A second call while one waits is dropped: the first reload serves both. */
export function whenIdle(go: () => void): void {
  if (!page) return go();
  page.whenIdle(go);
}

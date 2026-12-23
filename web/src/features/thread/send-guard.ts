// V0.quota-auto-continue: synchronous in-flight submit guard and concurrent
// thread.send deduplication, shared by the desktop and phone composers and
// useThreadCommands. Pure so both fronts stay in sync and unit tests run in Node.

/** Synchronous re-entrancy guard for composer / form submit handlers.
 *  Uses a plain closure flag (not async UI state) so rapid double-taps,
 *  multi-clicks, or key repeats within the same millisecond cannot launch
 *  duplicate commands before a re-render disables the button. */
interface SubmitGuard {
  /** Whether a submit is currently in flight. */
  busy(): boolean;
  /** Runs `fn` unless a submit is already in flight; returns false when skipped. */
  run(fn: () => Promise<boolean>): Promise<boolean>;
}

export function createSubmitGuard(onBusy?: (busy: boolean) => void): SubmitGuard {
  let active = false;
  return {
    busy: () => active,
    async run(fn) {
      if (active) return false;
      active = true;
      onBusy?.(true);
      try {
        return await fn();
      } finally {
        active = false;
        onBusy?.(false);
      }
    },
  };
}

/** Deduplicates identical concurrent in-flight thread.send calls on the same
 *  thread so rapid duplicate UI events reuse one request (and one commandId)
 *  instead of dispatching back-to-back copies. Once the in-flight request
 *  settles, subsequent intentional sends with the same text proceed normally. */
export function createSendDedupe<T>() {
  const inFlight = new Map<string, Promise<T>>();
  return (threadId: string, args: { text: string; attachments?: string[]; from?: string }, fn: () => Promise<T>): Promise<T> => {
    const key = JSON.stringify([threadId, args.text, args.attachments ?? null, args.from ?? null]);
    const existing = inFlight.get(key);
    if (existing) return existing;
    const p = fn().finally(() => {
      if (inFlight.get(key) === p) inFlight.delete(key);
    });
    inFlight.set(key, p);
    return p;
  };
}

/** Synchronous per-key in-flight guard for decision answers and action buttons: rapid double-taps
 *  or key repeats on the same key are dropped immediately before a re-render disables the button. */
export interface KeyGuard {
  busy(key: string): boolean;
  run<T>(key: string, fn: () => Promise<T>, fallback: T): Promise<T>;
}

export function createKeyGuard(onChange?: (active: ReadonlySet<string>) => void): KeyGuard {
  const active = new Set<string>();
  return {
    busy: (key) => active.has(key),
    async run(key, fn, fallback) {
      if (active.has(key)) return fallback;
      active.add(key);
      onChange?.(new Set(active));
      try {
        return await fn();
      } finally {
        active.delete(key);
        onChange?.(new Set(active));
      }
    },
  };
}

/** True while `action` is currently in flight on `id` (or on any thread when `id` is omitted). */
export function isCommandBusy(keys: ReadonlySet<string>, action: string, id?: string): boolean {
  if (id !== undefined) return keys.has(`${action}:${id}`);
  const prefix = `${action}:`;
  for (const k of keys) if (k.startsWith(prefix)) return true;
  return false;
}

/** V0.stop-after-send (1): how long Stop is held on a thread after a send from the composer. The unmeant Stop came
 *  2.6 s after its send; a regretted send is read before it is stopped. */
export const STOP_HOLD_MS = 4000;

/** V0.stop-after-send: the time of each thread's last send, so the composer's Stop (both fronts) and Esc (desktop)
 *  can hold off for a moment after it. One instance per page (`stopHold`); tests make their own. */
export function createStopHold() {
  const sentAt = new Map<string, number>();
  const left = (id: string, now: number) => {
    const at = sentAt.get(id);
    return at === undefined ? 0 : Math.max(0, at + STOP_HOLD_MS - now);
  };
  return {
    sent(id: string, now: number) {
      sentAt.set(id, now);
    },
    /** ms until Stop comes back on the thread, 0 when it is free */
    left,
    held: (id: string, now: number) => left(id, now) > 0,
  };
}

export const stopHold = createStopHold();

/** The reason shown on a held Stop (desktop button's tooltip, phone's Send title) */
export const STOP_HELD_REASON = "Just sent: Stop comes back in a moment";

/** V0.stop-after-send (1): the phone's one button is Stop only while a run goes on, the field is empty and Stop is
 *  not held; right after a send Send stays under the thumb. */
export function phoneShowsStop(s: { running: boolean; empty: boolean; held: boolean }): boolean {
  return s.running && s.empty && !s.held;
}

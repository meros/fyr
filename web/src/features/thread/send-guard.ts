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

/** V0.send-once (1): how long the same text on the same thread counts as the message the host just took. The same span
 *  as the host's check for a doubled message (InvDuplicateSendWindow). */
export const SEND_REPEAT_MS = 3000;

/** Sends one message once. Identical thread.send calls on a thread share the request under way (and its commandId).
 *  For SEND_REPEAT_MS after the host took a message, the same text again is that message, not a new one (V0.send-once
 *  (1)): a phone's keyboard can write its words back into the field after the send emptied it, and a second tap then
 *  finds them. The call answers true, so the composer empties its field. A failed send can be sent again at once, and
 *  so can a message with files and a press in a live view, which may be meant twice. */
export function createSendDedupe(now: () => number = Date.now) {
  const inFlight = new Map<string, Promise<boolean>>();
  const taken = new Map<string, { text: string; at: number }>(); // by thread: the last message the host took
  return (threadId: string, args: { text: string; attachments?: string[]; from?: string }, fn: () => Promise<boolean>): Promise<boolean> => {
    const text = args.text.trim();
    const last = taken.get(threadId);
    const age = last ? now() - last.at : -1;
    if (text && !args.attachments?.length && !args.from && last?.text === text && age >= 0 && age < SEND_REPEAT_MS) return Promise.resolve(true);
    const key = JSON.stringify([threadId, args.text, args.attachments ?? null, args.from ?? null]);
    const existing = inFlight.get(key);
    if (existing) return existing;
    const p = fn()
      .then((ok) => {
        if (ok) taken.set(threadId, { text: args.attachments?.length || args.from ? "" : text, at: now() });
        return ok;
      })
      .finally(() => {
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

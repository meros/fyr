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

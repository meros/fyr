// V0.readonly-client, V0.passkey-unlock (decision 0042 6): the lock mark of a read-only device, in the desktop rail and
// the phone header, beside the update mark. One component for both fronts; the phone's is the 44 px touch target, the
// only difference. It appears by itself when the front says the device is read-only (a switch made on another device
// reconnects the stream): it takes no focus and opens nothing until it is pressed.
//
// Its overlay is where the device unlocks: Unlock (the passkey, 5 minutes), Set up unlock (inside the window a full
// device opened), and, while unlocked, the minutes left and Lock now.
//
// V0.unlock-every-screen: a write the front refused for the lock asks with LockAsk, not with the mark. The mark lives in
// the inbox header on the phone, and most presses that write are made on other screens; the app draws LockAsk once, over
// every screen and dialog. Only the owner's own press opens it (unlock.ts askUnlock), and what was typed stays.
import { useEffect, useRef, useState, useSyncExternalStore } from "preact/compat";
import { AnchoredOverlay, Button } from "../../ui/index.ts";
import { ASK_TEXT, answerAsk, enrol, localLock, lock, lockWords, minutesLeft, passkeysWork, setCanUnlock, subscribeLock, unlock, unlockAsked, unlockedUntil, type LockState } from "./unlock.ts";
import { useFront } from "../../app/front.ts";

export { LOCK_TEXT } from "./unlock.ts";

export function LockMark({ on, lock: front = {}, skew = 0 }: { on: boolean; lock?: LockState; skew?: number }) {
// b44: on the phone the mark is a 44 px target for a finger
  const { phone } = useFront();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [now, setNow] = useState(() => Date.now());
  const btn = useRef<HTMLButtonElement>(null);
  const local = useSyncExternalStore(subscribeLock, localLock);
  const until = on ? unlockedUntil(front, local, skew, now) : null;
  const canUnlock = !!(front.unlock || local.unlock);
  const setup = !canUnlock && !!(local.setupUntil ?? front.setupUntil) && Date.parse((local.setupUntil ?? front.setupUntil) as string) - skew > now;
  // The minutes left move once a minute, and the mark closes when they end; the label is all that changes.
  useEffect(() => {
    if (until === null) return;
    const t = setInterval(() => setNow(Date.now()), Math.min(30_000, Math.max(1_000, until - Date.now())));
    return () => clearInterval(t);
  }, [until]);
  if (!on) return null;
  const close = () => {
    setOpen(false);
    setError("");
  };
  const act = async (f: () => Promise<{ ok: boolean; error?: string }>, then?: () => void) => {
    setBusy(true);
    setError("");
    const r = await f();
    setBusy(false);
    setNow(Date.now());
    if (!r.ok) {
      setError(r.error ?? "That did not work");
      return;
    }
    then?.();
  };
  const doUnlock = () => act(unlock, () => setOpen(false));
  const label = until !== null ? `Writes unlocked, ${minutesLeft(until - now)} left` : "This device is read-only";
  return (
    <>
      <button
        ref={btn}
        type="button"
        class={`umk lockmk${until !== null ? " open" : ""}${phone ? " b44" : ""}`}
        title={until !== null ? "Unlocked" : "Read-only"}
        aria-label={label}
        aria-expanded={open}
        onClick={() => (open ? close() : setOpen(true))}
      >
        <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
          <rect x="3" y="7" width="10" height="7" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.5" />
          <path d={until !== null ? "M5.5 7V5a2.5 2.5 0 0 1 5 0" : "M5.5 7V5a2.5 2.5 0 0 1 5 0v2"} fill="none" stroke="currentColor" stroke-width="1.5" />
        </svg>
        {until !== null && <span class="lockmk-m">{minutesLeft(until - now)}</span>}
      </button>
      <AnchoredOverlay open={open} anchor={btn} place="right" label={until !== null ? "Unlocked" : "Read-only"} layer onClose={close}>
        <p class={phone ? "umk-t m" : "umk-t"}>{lockWords({ unlockedFor: until === null ? null : until - now, unlock: canUnlock, setup, works: passkeysWork() })}</p>
        {error && (
          <p class={phone ? "umk-t m err" : "umk-t err"} role="alert">
            {error}
          </p>
        )}
        <div class={`lockmk-acts${phone ? " m" : ""}`}>
          {until !== null ? (
            <Button class="btn" disabled={busy} onClick={() => void lock().then(() => setOpen(false))}>
              Lock now
            </Button>
          ) : canUnlock ? (
            <Button class="btn p" disabled={busy} onClick={() => void doUnlock()}>
              Unlock
            </Button>
          ) : setup && passkeysWork() ? (
            <Button class="btn p" disabled={busy} onClick={() => void act(enrol)}>
              Set up unlock
            </Button>
          ) : null}
        </div>
      </AnchoredOverlay>
    </>
  );
}

/** V0.unlock-every-screen: a refused write asks here for the unlock, on whatever screen the press was made. The app draws
 *  it once for both fronts, so it is there whether or not the lock mark is; the phone's buttons are 44 px, the only
 *  difference. It is a card at the top, over an open dialog, not a dialog of its own: it takes no focus, no key and
 *  nothing the owner types in (U26). `route` and `dialogs` say where the owner is: leaving the screen, or closing the
 *  dialog that was up when it asked, is a Not now, so no write waits for an answer out of sight. */
export function LockAsk({ on, lock: front = {}, skew = 0, route, dialogs, phone }: { on: boolean; lock?: LockState; skew?: number; route: string; dialogs: readonly number[]; phone: boolean }) {
  const local = useSyncExternalStore(subscribeLock, localLock);
  const [busy, setBusy] = useState(false);
  const canUnlock = on ? !!(front.unlock || local.unlock) : undefined;
  useEffect(() => setCanUnlock(canUnlock), [canUnlock]);
  const asking = !!local.asking;
  const from = useRef<{ route: string; top: number | undefined } | null>(null);
  useEffect(() => {
    if (!asking) {
      from.current = null;
      return;
    }
    const f = (from.current ??= { route, top: dialogs.at(-1) });
    if (f.route !== route || (f.top !== undefined && !dialogs.includes(f.top))) answerAsk(false);
  }, [asking, route, dialogs]);
  // Unlocked, or made a full device, from somewhere else meanwhile: what waits goes. Only a change counts: a page that
  // still believes in an unlock the front has forgotten (it restarted) was just refused, and must ask.
  const free = !on || unlockedUntil(front, local, skew) !== null;
  const wasFree = useRef(free);
  useEffect(() => {
    if (asking && free && !wasFree.current) answerAsk(true);
    wasFree.current = free;
  }, [asking, free]);
  if (!asking) return null;
  const go = () => {
    setBusy(true);
    void unlockAsked().finally(() => setBusy(false));
  };
  return (
    <div class={`lockask${phone ? " m" : ""}`} role="group" aria-label="Unlock this device" data-fyr-busy="">
      <div class="lockask-t" role="status">
        <p>{ASK_TEXT}</p>
        {local.askError && <p class="lockask-why">{local.askError}</p>}
      </div>
      <div class="lockask-acts">
        <Button class="btn" onClick={() => answerAsk(false)}>
          Not now
        </Button>
        <Button variant="primary" class="btn p" disabled={busy} onClick={go}>
          Unlock
        </Button>
      </div>
    </div>
  );
}

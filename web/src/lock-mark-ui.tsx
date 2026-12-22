// V0.readonly-client, V0.passkey-unlock (decision 0042 6): the lock mark of a read-only device, in the desktop rail and
// the phone header, beside the update mark. One component for both fronts; the phone's is the 44 px touch target, the
// only difference. It appears by itself when the front says the device is read-only (a switch made on another device
// reconnects the stream): it takes no focus and opens nothing until it is pressed.
//
// Its overlay is where the device unlocks: Unlock (the passkey, 5 minutes), Set up unlock (inside the window a full
// device opened), and, while unlocked, the minutes left and Lock now. A write the front refused for the lock opens this
// same overlay, but only when the owner's own press sent it (unlock.ts askUnlock): it asks, and what was typed stays.
import { useEffect, useRef, useState, useSyncExternalStore } from "preact/compat";
import { AnchoredOverlay, Button } from "./ui/index.ts";
import { answerAsk, enrol, localLock, lock, lockWords, minutesLeft, passkeysWork, setCanUnlock, subscribeLock, unlock, unlockedUntil, type LockState } from "./unlock.ts";
import { useFront } from "./front.ts";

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
  useEffect(() => {
    setCanUnlock(() => on && canUnlock);
  }, [on, canUnlock]);
  // The minutes left move once a minute, and the mark closes when they end; the label is all that changes.
  useEffect(() => {
    if (until === null) return;
    const t = setInterval(() => setNow(Date.now()), Math.min(30_000, Math.max(1_000, until - Date.now())));
    return () => clearInterval(t);
  }, [until]);
  if (!on) return null;
  const shown = open || !!local.asking;
  const close = () => {
    setOpen(false);
    setError("");
    if (local.asking) answerAsk(false);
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
  const doUnlock = () =>
    act(unlock, () => {
      setOpen(false);
      if (local.asking) answerAsk(true);
    });
  const label = until !== null ? `Writes unlocked, ${minutesLeft(until - now)} left` : "This device is read-only";
  return (
    <>
      <button
        ref={btn}
        type="button"
        class={`umk lockmk${until !== null ? " open" : ""}${phone ? " b44" : ""}`}
        title={until !== null ? "Unlocked" : "Read-only"}
        aria-label={label}
        aria-expanded={shown}
        onClick={() => (shown ? close() : setOpen(true))}
      >
        <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
          <rect x="3" y="7" width="10" height="7" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.5" />
          <path d={until !== null ? "M5.5 7V5a2.5 2.5 0 0 1 5 0" : "M5.5 7V5a2.5 2.5 0 0 1 5 0v2"} fill="none" stroke="currentColor" stroke-width="1.5" />
        </svg>
        {until !== null && <span class="lockmk-m">{minutesLeft(until - now)}</span>}
      </button>
      <AnchoredOverlay open={shown} anchor={btn} place="right" label={until !== null ? "Unlocked" : "Read-only"} layer portal={false} onClose={close}>
        <p class={phone ? "umk-t m" : "umk-t"}>{lockWords({ unlockedFor: until === null ? null : until - now, unlock: canUnlock, setup, asking: !!local.asking, works: passkeysWork() })}</p>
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
          {local.asking && (
            <Button class="btn" disabled={busy} onClick={close}>
              Not now
            </Button>
          )}
        </div>
      </AnchoredOverlay>
    </>
  );
}

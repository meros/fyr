// V0.readonly-client (decision 0042 6): the lock mark of a read-only device, in the desktop rail and the phone header,
// beside the update mark. One component for both fronts; the phone's is the 44 px touch target, the only difference.
// It appears by itself when the front says the device is read-only (a switch made on another device reconnects the
// stream): it takes no focus and opens nothing until it is pressed.
import { useRef, useState } from "preact/hooks";
import { AnchoredOverlay } from "./ui/index.ts";

export const LOCK_TEXT = "This device is read-only: it reads everything and changes only its own view (read marks, snoozes, pins). Switch it back from a full device in Settings → Sign-in, or with fyr device readonly on the host.";

export function LockMark({ on, phone }: { on: boolean; phone?: boolean }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  if (!on) return null;
  return (
    <>
      <button ref={btn} type="button" class={`umk lockmk${phone ? " b44" : ""}`} title="Read-only" aria-label="This device is read-only" aria-expanded={open} onClick={() => setOpen(!open)}>
        <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
          <rect x="3" y="7" width="10" height="7" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.5" />
          <path d="M5.5 7V5a2.5 2.5 0 0 1 5 0v2" fill="none" stroke="currentColor" stroke-width="1.5" />
        </svg>
      </button>
      <AnchoredOverlay open={open} phone={phone} anchor={btn} place="right" label="Read-only" layer portal={false} onClose={() => setOpen(false)}>
        <p class={phone ? "umk-t m" : "umk-t"}>{LOCK_TEXT}</p>
      </AnchoredOverlay>
    </>
  );
}

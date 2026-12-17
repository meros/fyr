# V0.no-interrupt-hardening: close U26 holes across touch/IME input, phone screens, decision cards, hidden-tab reloads and async navigation

→ U26, V0.no-interrupt (4), V0.no-interrupt-rest (3). *Amends V0.no-interrupt (4): a hidden tab defers reload while a dialog, phone form/settings screen, active decision card or non-empty focused field holds owner work.*

**Why.** An audit of the web client found remaining paths where background activity or async replies could interrupt the owner or discard unsaved input, alongside an SSE reconnect race and timer/listener leaks.

(1) **Touch, pointer and IME/voice activity.** `activity.ts` now listens to `pointerdown`, `input` and `keydown` (not `keydown` alone), so touch taps and mobile IME/voice input count as owner activity for both reload deferral (`busyNow`) and post-answer navigation guards (`lastKeyAt`).

(2) **Busy surfaces beyond modal roles.** Full-screen interactive phone screens (`MNew`, `MProject`, phone Settings) and active decision cards (`AskCard`, `MAsk` when open or holding in-progress answers, and approval/effect cards while the decline-reason line is open) carry `data-fyr-busy`, checked by `BUSY_SELECTOR` in `busyNow()`.

(3) **Hidden-tab reload deferral.** `ownerBusy` no longer returns `false` unconditionally when `hidden: true`. Switching tabs or apps while a dialog, phone form/settings screen, decision card or non-empty focused field is open defers `location.reload()` until clear; an otherwise idle hidden page still reloads immediately.

(4) **Async navigation and focus guards.** `create` → `tryOpen` (`app-projects.tsx`) now checks a `moveOnAfterAnswer`-style guard against live navigation/dialog state and interaction timestamps before opening the newly created thread, and clears pending poll timers on unmount. `submitAsk` (`app-cards.tsx`) and `leaveGone` (`app-actions.tsx`) read live refs (`secRef`, `viewRef`, `zoneRef`, `orderRef`, `walkRowsRef`) after `await` instead of stale render closures. `MAsk` (`phone-cards.tsx`) focuses its "Other…" input only on an explicit user tap rather than on mount when returning to a thread whose card already had `otherOpen: true`.

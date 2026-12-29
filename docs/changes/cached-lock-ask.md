# V0.cached-lock-ask: a press on a read-only device asks for the passkey also before the front has said what the lock is

→ SPEC 5.4 (the passkey unlock). *Amends V0.unlock-every-screen (1): "not said yet" now holds for a page drawn from its stored copy too.*

**The situation.** The owner opens Fyr on a read-only phone or computer and presses something at once, before the page has heard from the front. The press should ask for the passkey. Instead it was refused with "This device is read-only … Switch it back from a full device", though the device had a passkey.

**What was wrong.** The page draws from its stored copy first. That copy says the device is read-only and, on purpose, holds no lock, because an unlock ends by itself. The store read the missing lock as an empty one, and `LockAsk` read the empty one as "this device has no passkey". So a press in that moment asked nothing. V0.unlock-every-screen meant such a page to try the passkey, but only a page with no stored copy did.

**What changed.** The store keeps "the front has not said" (no lock) apart from "it has no passkey here" (a lock without `unlock`). While the front has not said, the refusal is enough and the passkey is tried. Desktop and phone share the code. Nothing new appears by itself: only the owner's own press asks, as before (U26).

**How it was found.** `make web-auth` failed once on the phone at "the switch to change after the unlock". Holding only the reply of GET /api/front/state made 16 of 16 presses fail, on desktop and phone, with the same two lines. The CI run kept no trace, so that it was this and not the next point is inferred.

**The test had a gap of its own.** A host's page scrolls to the tab's section in an effect that runs after the switch is drawn. The test measured the switch once, so a late effect could move it before the press. It now lets that effect run before it measures.

*Tests:* `web/test/lockmark.test.ts` (the stored copy's lock is unknown, and a press then asks). `web/test/auth.e2e.mjs` phase 3 waits for the stored copy and holds the front's state until the switch has changed, so it always presses in that moment; it fails on the earlier client on desktop and phone.

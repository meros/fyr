# V0.toast-spot: with a thread open, the Undo toast hangs under the thread's header, off the chips and the composer

→ V0.118 (4), U8, V0.settle-request, V0.next-step-chips. *Amends V0.118 (4)'s "the desktop toast (bottom centre) and the phone toast (above the bottom bar or the composer at rest)" for a screen with a thread open.*

Why: after a settle, the next thread opens, and the bottom of that thread is exactly where the owner acts next: the next-step chips (with the agent's "Settle: …"), the docked card and the composer. The desktop toast sat bottom centre of the window, over the composer and close to the chips; the phone toast sat right on the chips. So the toast covered the next thread's Settle for its few seconds, the very control the owner wanted to press next.

1. **Place.** While a thread is open (desktop: the thread pane; phone: the thread screen), the toast hangs 8 px under the top edge of the thread's conversation, over its oldest visible lines; on a tab without a conversation (Changes, PR) it hangs under the header. On the desktop it is centred on the conversation (not on the window, so it never straddles the list); on the phone it keeps its width (12 px from each edge). It covers no header control, chip, docked card or composer.
2. **Elsewhere unchanged.** With no thread open (the desktop's status screen; the phone's inbox, search, settings and other screens) the toast stays where it was: bottom centre on the desktop, above the bottom bar or the bottom edge on the phone.
3. **Motion.** At the thread spot it drops down from the header (12 px) instead of rising; the leave is the same fade.
4. **Measured once.** The spot is read from the layout when the toast appears, when the open thread changes and when the window is resized, never on an ordinary render (V0.38 (5)). One helper for both fronts: `web/src/toast-spot.ts`.
5. **While the owner types** (U26): the toast takes no focus and changes no key, as before; it no longer covers the composer at all.

Tests: the layout test's section "V0.toast-spot": desktop 1280 × 800, `e` on a thread, the next thread opens, the toast is under the header within 16 px of the conversation's top, centred on it, and covers no `.nsteps`, `.dockrun`, `.dcard` or composer; phone 390 × 844, settle from the ⋯ sheet, the inbox toast stays above the bottom bar, then another thread opens and the toast hangs under its header, covering none of them.

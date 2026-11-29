# V0.quota-handover-buttons: the quota wait line gives its Hand over buttons room on phone and desktop

→ V0.quota-account-out. *Amends V0.quota-account-out (3).*

Above the composer on a quota-stopped thread, `QuotaHandover` placed "Hand over…" and "Hand over all N…" on the same single flex row as the status text, and used `.m-bt` (52 px sheet buttons with `min-width: 0` and no `flex: none`) on the phone. Both buttons shrank and hard-clipped their labels while crushing the status line to a few words.

1. **One markup, two rows on the phone.** `QuotaHandover` renders `.btn` controls inside `.sys-acts` beside `.sys-msg` (`web/src/agent-status.tsx`). On the desktop (`layout.css`), `.sys[data-quota-out]` uses compact 26 px `.btn` controls (`flex: none`, matching `.lftb` and `.wtsb`) and wraps onto a second row when the thread pane is narrow. On the phone (`phone.css`), `.m-app .m-status[data-quota-out]` stacks `.sys-acts` below `.sys-msg` with 44 px touch targets and lets the status text wrap instead of cutting off.
2. **Layout test.** `web/src/mock.ts` gives `?quotaw=1` peer threads on one `quotaAccount`, and `web/test/layout.e2e.mjs` checks on desktop (1280×800) and phone (390×844, 360×640) that both buttons fit without clipping or overlapping, stay inside the viewport, and sit under the status line at ≥ 44 px on the phone.

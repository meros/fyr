# V0.lock-sheet-on-top: the phone header's lock and update sheets open on top, in every skin

→ web client; no rule change. V0.readonly-client, V0.passkey-unlock, V0.update-off-top.

On a phone in the botanical, aurora, solstice or meadow skin, a press on the lock mark of a read-only device opened its sheet inside the header: a 46 px strip at the top of the screen, under the inbox list. Set up unlock and Unlock could not be pressed, and on the phone that sheet is the only place to set up or use the passkey, so such a phone could not unlock at all. The update mark's sheet beside it had the same fault.

The cause was not a z-index. Those skins give the phone header (`.m-ih`) a `backdrop-filter`, and an element with a filter is the containing block of its absolute and fixed descendants as well as a stacking context of its own. Both marks rendered their `AnchoredOverlay` with `portal={false}`, so the sheet's `.m-scrim` (`position: absolute; inset: 0`) took its size from the 52 px header, and its `z-index` counted only inside the header. The warm and ceramic skins set no filter there, which is why the fault followed the skin.

`AnchoredOverlay` now always portals an anchored phone sheet to `.m-app`. An anchor is a control in some chrome, and the sheet must not depend on what that chrome's styles are. `portal` now matters only for an unanchored sheet. Both marks drop `portal={false}`. On the desktop the overlay is the anchored card (`.lcpop`, fixed), which was never affected. The Merge dialog's `portal={false}` stays: it is unanchored and mounted at the app's modal layer, not in a header.

The layout test (`web/test/layout.e2e.mjs`, sections `V0.lock-sheet-on-top`) opens both marks on the desktop and at 390×844 and 360×640, in the warm and aurora skins. It checks that the overlay is taller than a strip and on screen, and that `elementFromPoint` at the centre of its sentence and of each button returns that element. The mock's `&readonly=setup` opens a passkey setup window, so the lock overlay offers Set up unlock. With the fix reverted, 8 of the 48 checks fail, all in the aurora phone sections: the sheet is 58 px high at the top of the screen, and the topmost element at Set up unlock is the inbox's lens bar. With the fix, all 48 pass.

Nothing in this change appears by itself: the sheets open only from the owner's press on the mark, as before.

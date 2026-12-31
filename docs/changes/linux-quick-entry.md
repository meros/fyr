# V0.linux-quick-entry: one key opens a small window that starts a thread, in the Linux app

→ 5.4, decision 0057 (slice 2, quick entry), V0.native-quick-entry, V0.linux-desktop, V0.desktop-chromium. No rule change.

The situation: the owner thinks of something to start while they do something else. Until now that took the window, the project and the form.

1. **The window** is GTK, not Chromium, and is made hidden when the app starts, so a press shows it at once. With layer-shell (Sway, Hyprland, niri, Plasma) it lies above the other windows; without it (GNOME) it is a normal window that asks for focus with the press's activation token. It holds the text, the project (the last one is chosen), up to four pictures pasted from the clipboard, and, while nothing is written, what waits for the owner. Arrow down and Enter opens that card in Fyr's window.
2. **Enter starts the thread, Shift+Enter makes a line, Esc closes, and the same key closes it again.** Closing keeps the text, the pictures and the project. The text goes only when fyrd says `done`; until then the same entry carries the same `commandId`, so a lost answer starts no second thread.
3. **Never interrupt (U26).** It opens only from the owner's press: the key, "New thread…" in the tray, or `fyr-desktop -quick`. The rows are those of the moment it opened, so nothing that arrives changes what the next key opens. An entry that fails after its window was closed is said in a notification, and the text is kept.
4. **The key** goes through the desktop's GlobalShortcuts portal. The portal exports the interface also where nothing stands behind it, so only a key it says it bound counts. The first time a desktop may ask in its own dialog, so the app asks only when the owner turns the key on in Settings, and at later starts only for a key that is on. It first tells the portal its app id, which the portal wants before anything else.
5. **Where the desktop gives apps no key**, Settings shows the exact line to add to Sway's, Hyprland's or niri's config; elsewhere the command to give a shortcut of the desktop's own. `fyr-desktop -quick` opens it in the running app, or starts the app in the tray with it.
6. **Who starts the thread.** The app acts as the client its window is signed in as: when a page of Fyr has loaded with a new session, the app stores its device again with it. A read-only window's quick entry is refused with fyrd's word.

On layer-shell the window has the keyboard until it closes. With "on demand" Sway gives the keys back to the window under it, and what the owner writes goes there.

**Desktop and phone:** the window and its row in Settings (This device, Quick entry) are the Linux app's only: a phone has no key to press outside the page, and neither has a browser. Decision 0057 (5) has the Mac's.

Not yet: while Fyr's notifications are off on the computer the app has no device at fyrd, and quick entry says that it needs them.

Tests: `internal/desktop/quick_test.go`, `internal/desktop/shortcut_test.go` (a portal on a private bus), `TestChromeWindowTellsTheAppItsSession`, `web/test/desktop-app.test.ts`. By hand in a headless Sway, with a fake owner socket and with a real `fyrd` and Chromium: long texts, long titles, pictures, a refusal, a failure after closing, the same key twice.

*Amended by V0.linux-offers: quick entry works with notifications off too.*

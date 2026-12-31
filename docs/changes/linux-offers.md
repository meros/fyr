# V0.linux-offers: the Linux app's notifications take an answer, and its tray lists what waits

→ 5.4, decision 0057 (slice 2, sections 1 to 3); builds on V0.native-offers, V0.native-quiet-device, V0.linux-desktop and V0.linux-quick-entry. The Mac's is V0.mac-offers.

The situations (`docs/INFORMATION.md`): "A push", "Triage the inbox", "Decide a question", "Approve a merge". Why: a notification could only open its thread, one that was handled elsewhere stayed, and the tray did not say that something waits.

1. **The front decides, the app draws.** The app registers with `offers: 1`, shows the actions the front sent, in its order, and sends back which one was pressed. It has no rule about threads or merges.
2. **What the desktop can draw decides the buttons.** The app asks the notification server for its name and capabilities, and again when another takes over. Every choice shows, or none does and "Open" stands in their place: some of the answers would read as all of them. GNOME drops what is over three without a word, so three is its limit. mako and dunst show no buttons, and there a click on the notification opens the card. "Reply" with a text field shows where the server says `inline-reply`; swaync says so also when it is turned off, so there "Reply in Fyr" stands beside it.
3. **A press that did not go through** puts the front's word in that notification, without a sound and with what the owner typed. It opens nothing, except for `locked`, where the owner has to unlock in the window. What could not be sent now keeps its buttons, and pressing again is the same press. A late answer never covers a newer notification.
4. **The lock.** While logind says that the session is locked, a notification that arrives shows `private` and no action, and a press does nothing; after the unlock it gets its words without a second alert. That logind says "not locked" proves nothing where the locker does not tell it, so it allows nothing by itself. The app takes no sleep inhibitor for this.
5. **The tray** has the count on its icon and as its status (`NeedsAttention`), and the menu lists what waits: the inbox's word for the move, the title and the subject, at most ten lines, the last one saying how many more. A press opens that card. When fyrd has been silent for 20 s the list goes: a list nobody updates is not shown as true.
6. **Notifications off** makes the app a quiet device, so that the list and quick entry go on. With a fyrd that knows no quiet device the app is removed, as before.
7. **One D-Bus connection for the app's lifetime**: GNOME takes an app's notifications away when the connection that sent them closes.

**While the owner types (U26).** Nothing here opens or takes the focus by itself. A new list changes a number and lines that are already in the menu; a window opens only from a press.

**Desktop and phone:** the difference is decision 0057's (7): the phone's notifications open the thread until its own slice.

Tests: `internal/desktop/center_test.go`, `bus_test.go` (a server on a private bus), `device_test.go`, `tray_test.go`, and `TestTheLockAloneTakesNoInhibitor` in `internal/logind`. By hand in a headless Sway against a server with buttons and one without, a tray host and a logind of the test's own: an answer, a reply that is refused, a withdraw, the lock and the unlock, the tray's lines and their press.

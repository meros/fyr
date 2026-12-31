# V0.mac-offers: the Mac app's notifications take an answer, its menu-bar item lists what waits, and one key starts a thread

→ decision 0057 (slice 3: sections 1, 3, 5 and 6); builds on V0.mac-notify, V0.mac-shell and V0.app-session-at-start. *Amends V0.mac-notify (3).*

The situations (`docs/INFORMATION.md`): "A push", "Triage the inbox", "Decide a question", "Approve a merge". Why: a notification could only open its thread, one that was answered elsewhere stayed, and nothing said what waits without the window.

1. **The front decides, the app draws.** The app registers with `offers: 1` and its window's session cookie, reads the lines of `docs/API-v0.md` and sends back which action was pressed. It has no rule about threads or merges. A line of a kind it does not know shows nothing.
2. **What is without AppKit is a module of its own**, `macos/Sources/FyrOffers`: the lines, what a notification shows (`Card`), what is on the screen now (`Shelf`), a press and its answer, the draft of quick entry, the key. It needs only Foundation, so its tests run without a screen.
3. **Buttons.** Each set of actions is a category, registered before the notification that uses it. The front's order stays; the reply comes after the answers and before what puts the question off. macOS shows about two and keeps the rest in Options. With more actions than a category lists, only Open and the reply are shown, never some of the answers.
4. **The lock.** Every action that writes, one with an unknown role too, is `authenticationRequired`, and the app looks at the lock itself before it sends (`CGSessionCopyCurrentDictionary`). A notification that arrives while the Mac is locked shows `private` and no action; after the unlock it gets its words. The system's own lock notification is a hint that only makes this faster.
5. **A press that did not go through** changes that notification's text. It makes no sound, shows no banner and opens nothing, except for `locked`, where the owner has to unlock in the window. What cannot be sent now keeps its buttons, and what the owner typed is in the text. A late answer never covers a newer notification.
6. **The menu-bar item** has the count and opens a popover: each row with its title, subject and move, how many more there are, how many threads work, New thread…, Open Fyr, and More with the rest of the menu (a right click opens that at once). A list nobody updates any more is not shown as true: the popover says that Fyr does not answer. The Dock badge keeps its rule.
7. **Quick entry** is a panel that takes the keyboard without making Fyr the active app: Enter starts, Shift-Enter makes a line, Esc closes. The text stays when it closes and over a restart of the app; a picture stays until the app ends. It sends the same draft with the same command id, so a lost answer never starts two threads. While nothing is written it lists what waits, and the down arrow and Enter open a row.
8. **The key** is Control-Option-Space, registered with `RegisterEventHotKey` (on macOS 15.8 it asked for no permission and the press came); Quick Entry Key… in the menu changes it or turns it off. macOS has the same key for "select the next input source", which the key's window says.

**While the owner types (U26).** Nothing here opens or takes the focus by itself: the popover, quick entry and the key's window open from the owner's press only, and a new list changes a number. If a thread could not be started after quick entry was closed, one notification says so and the text is kept.

**The list needs the notifications to be on for this Mac in Fyr's settings**, because it comes on the same stream; the popover says so when they are off. Notifications that macOS blocks do not stop it.

**The difference between desktop and phone** is decision 0057's: the phone's notifications open the thread until its own slice.

*Amended by V0.mac-quiet-device: the list and quick entry work with this Mac's notifications off.*

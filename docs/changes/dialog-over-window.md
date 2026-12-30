# V0.dialog-over-window: a dialog covers the whole window, wherever it was opened from

→ web client; the same fault as V0.menu-portal had for menus. No rule change.

**The situation.** On the desktop, the owner opens a workspace's page and presses "Save as stack…" or "Ship local changes…". The thread list stayed on top: undimmed over the left part of the scrim and, in a window of 1280 px, over the left part of the dialog itself. In a wide window the dialog did not reach the list, so only the missing dimming showed. A press on the list opened a thread and lost the dialog.

**The cause.** `DialogScrim` was drawn where its component stands. The main pane has `view-transition-name: fyr-pane` (`refresh.css`), and a view-transition name makes a stacking context, so the scrim's `z-index` counted only inside the pane. The list beside it (`.ib`) has `z-index: 1` and lay over all of it.

**Which dialogs.** All desktop dialogs go through `DialogScrim`:

- Opened inside a pane, and wrong: Save as stack and Ship local changes.
- Mounted by the app's modal layer, outside the pane, and right already: New thread and its New project step, the folder picker, confirmations, Merge, Project, What runs this thread, Make a workspace and Add threads, Snooze.

**The fix.** `DialogScrim` draws itself in `<body>`, as menus and popovers do, so the next dialog opened from a pane is right too. What a dialog reads from where it stands (`useFront` and the other contexts) still comes from there. Focus in, Tab, the return of the focus, Esc and Back do not depend on the place. A dialog over a dialog stays on top: the later one comes later in `<body>`, and a confirmation has the higher `z-index`.

The folder picker had a wrapper (`.fmodal`) around its dialog that only the layout test looked for; it is gone, and the class is on the dialog's scrim.

**The phone** does not change: its sheet (`BottomSheet`) already covers the whole screen there, with no pane beside it. The test checks that as well.

The layout test (section `V0.dialog-over-window`) opens Ship local changes from a workspace's page at 1280 px and asks what is on top at points across the whole window; then it presses over the list and checks that the dialog closes, that no thread opens and that the focus is back on the button. Without the fix 190 points are not covered and the press opens a thread.

**A race in an older check.** The section `V0.workspace-stacks-ui` typed in the command field as soon as Save as stack was drawn, but the dialog takes the focus in an effect about 10 ms later (the same with and without this change, measured on 12 openings each). It failed 2 of 8 runs under load. It now waits until the dialog has the focus.

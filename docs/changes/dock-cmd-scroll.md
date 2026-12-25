# V0.dock-cmd-scroll: an expanded command in a Run card grows and scrolls

→ V0.one-decision, V0.round, Decision 0049.

No rule change.

When `.ui-code` and `.ui-card.dockrun .ui-code.runc-cmd` moved into `components.css` (`layer(components)`), `.dockrun .dock-full .runc-cmd` stayed in `layout.css` (`layer(layout)`). Because the components layer outranks the layout layer, `max-height: calc(2lh + 18px)` and `overflow: hidden` won over `max-height: 40dvh` and `overflow-y: auto`. A Run card in Your round and an expanded Run card in the thread dock clipped any command longer than two lines and could not be scrolled.

1. **Move `.dock-full` into `components.css`.** `.ui-card.dockrun .dock-full` and `.ui-card.dockrun .dock-full .ui-code.runc-cmd` sit in `layer(components)` right after the collapsed dock rule, freeing the expanded command box to grow up to `40dvh` and scroll vertically with a thin scrollbar on both desktop and phone.
2. **Long single-line commands in the dock.** When a command has only one line and nothing shortened (`!more`), `DockCommand` renders it in `.dock-full` from the start so a single line that wraps past two visual lines on a narrow phone screen is never silently clipped without a way to expand or scroll.
3. **Layout test.** `web/test/layout.e2e.mjs` checks on desktop and phone that expanding a docked Run card and opening a Run card in Your round both show the whole command without clipping, carry `overflow-y: auto`, and scroll when a long script exceeds `40dvh`.

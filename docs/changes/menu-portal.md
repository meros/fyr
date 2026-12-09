# V0.menu-portal: a menu opened in the inbox draws above the thread pane

→ amends V0.31 (the right-click menu) and V0.lens-quiet (the project filter menu).

Why: the inbox (`.ib`) and the thread header (`.thh`) each set `z-index: 1`, so each is its own stacking context. A
menu drawn inside the inbox had its `z-index: 60` only within the inbox, and the thread header, later in the page,
drew over every part of the menu that reached past the inbox's edge. The project filter's menu opens at the button
beside the search field and is wider than the room left in the inbox, so its first entries sat under the header.

1. `ContextMenu` (menu-ui.tsx) is drawn in `<body>` through a portal, so its fixed place and its z-index are the
   page's. This covers every caller: the project filter and section lens, the row's right-click menu and the load menu.
   Its keys, its focus and its close on a press outside are unchanged (they are on the menu's own element).
2. The layout test (section `V0.menu-portal desktop`) opens a thread, opens the project menu, and checks that each
   entry is the top element at both its ends.

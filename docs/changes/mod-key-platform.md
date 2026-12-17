# V0.mod-key-platform: shortcut hints name Ctrl off a Mac

The search field's key cap, the key-hint bar (queue as message, undo), the composer's answer hint, the diff comment's send hint, the undo toast and the design workbench all said ⌘, also on Linux and Windows, where the key that works is Ctrl. The handlers always took either key (`metaKey || ctrlKey`); only the labels were Mac-only.

`web/src/modkey.ts` decides once from the browser (`navigator.platform` and the user agent: Mac, iPhone, iPad, iPod) and `mod(key)` writes the hint: `⌘K` on a Mac, `Ctrl+K` elsewhere. Every hint above uses it. The tooltip parser already reads `Ctrl+K` as one key cap. Desktop and phone share it; the phone shows none of these hints.

`web/test/modkey.test.ts` checks it.

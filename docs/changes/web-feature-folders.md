# V0.web-feature-folders: web/src is in folders by what the code is for

No rule change.

**Why.** About 320 files sat flat in `web/src`. Which ones belonged together (a thread's view and its logic, the shell's hooks, the hosts' screens) showed only in their names.

A pure move: no code changed, only paths and the imports that name them.

- `app/`: the shell (App, `useShell`, the `app-*` hooks, the desktop, the shared slices), routes, navigation, keys and the entry stylesheet with the global CSS.
- `api/`: the Api (`api/index.ts`; the `api.ts` barrel is gone), the one fetch (`api/fetch.ts`, which was `http.ts`), the decoder, URLs, retry and the host feed.
- `state/`: the store, undo, the cache, sync, seen, prefs, drafts, the thread commands and the wire types (`state/types/`).
- `features/<domain>/`, each with its logic, view and CSS side by side: `inbox`, `thread` (with the conversation, composer, attachments, tool calls, cards and previews), `changes`, `goals`, `round`, `projects`, `providers`, `hosts`, `new-thread`, `snooze-quiet`.
- `settings/` (unchanged, plus its CSS), `phone/` (the phone-only shells and sheets), `ui/` (the primitives, now also icons, motion, menus, tooltips, popovers and dialogs), `pwa/` (install, push, the service worker), `mock/` (unchanged).

Paths in the docs, CLAUDE.md, the build scripts and the tests follow.

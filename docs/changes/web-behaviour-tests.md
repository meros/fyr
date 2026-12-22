# V0.web-behaviour-tests: the web tests check what the client does, not the text of its source files

→ tests only; amends no rule. No rule change.

**Why.** About 30 web test files read files under `web/src` by name and matched regular expressions against their text (`read("phone.tsx")`, `/undoLive\(entry,\s*Date\.now\(\)/`). A rule held only while its code stayed in that file and was spelled that way, so moving a function, renaming a prop or splitting a module failed tests that guarded nothing real, and a real break that kept the spelling passed.

1. **Components render in the unit tests.** `web/test/text-loader.mjs` compiles `.tsx` with esbuild and the bundle's JSX settings, and `web/test/dom.ts` is a small DOM (Node, Element, Text, document, window, the media queries and observers components touch) for Preact to mount into. `mount` and `withMount` flush effects with `act` and let a test query what was drawn with a CSS-like selector, fire events and read `document.activeElement`. It has no layout; a rule about sizes or placement stays in `test/layout.e2e.mjs`.
2. **Source is found by symbol.** A rule that is about code and has no render (no `fetch(` outside the HTTP module, one module sends `thread.answer`, a timer is cleared) goes through `web/test/source.ts`: `declaration(name)` finds the file and text of a function or const wherever it lives, `filesMatching` scans every file with an allow-list found by symbol, and `cssFor(selector)` and `cssRules()` find a stylesheet rule by its selector in any `.css` file. No test reads a `web/src` file by its name any more.
3. **Every rule a regex guarded is still guarded**, by a pure test, a render, a symbol check or a CSS rule check; the PR lists them file by file. Some scans now cover the whole client where they covered one or two files.
4. **Dropped:** one check that a stale comment was gone from the merge dialog (it guarded comment text, no behaviour).

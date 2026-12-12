# V0.picker-held-key: the folder picker holds a Tab or Enter pressed before the typed folder's listing has loaded

→ amends V0.42 (the host folder picker's keyboard).

**The flake.** The layout test V0.42 (the New thread dialog's folder picker from the keyboard) failed 5 checks in a full layout run on a host short of memory, and passed alone: Tab did not complete `~/src/ac`, Enter did not open `~/src/acme/`, Tab did not complete `o`, Enter did not pick the folder, and ArrowDown did not reach a row.

**The race was in the picker, not only in the test.** When the typed path names a new folder (`~/src/ac` names `~/src`), the picker loads that folder's listing in a `useEffect`, which Preact runs after the next paint (a frame, then a timer). Tab and Enter did nothing until that listing matched the typed folder, and an unhandled Tab took its default: the focus left the field, so every later key went elsewhere and all the following checks failed with it. The test's `settle()` after typing resolves on the first quiet frame, which can be before the effect's timer runs; Chrome runs an input event ahead of a waiting timer, so under load the Tab arrived first. An owner who pastes a path and presses Tab at once meets the same race.

**Reproduced.** V0.42 alone with the `settle()` between each typing and its key removed: 5 of 9 checks failed (the same 5) in 2 of 3 runs on main. The full layout run with four busy loops beside it, and V0.42 alone 10 times with six, passed on main: the race needs the effect's timer to lose to the key, which load alone made rare here.

1. A Tab or Enter in the picker's field while the typed folder's listing still loads is held (`web/src/folder-picker.tsx`) and runs once that listing arrives; a held Tab keeps the focus in the field. Typing on drops the held key, so it never acts on text the owner has since changed. The key is the owner's own press, so nothing acts by itself.
2. The V0.42 test sends each key right after its typing, without the `settle()` between them, so it now checks the fast typist's case. After the change: that test alone 8 of 8 passed.
3. The picker is one component on desktop and phone, so both get it.

# V0.web-app-shell: the web client's shell is one hook, five shared slices and a component per front

No rule change.

**Why.** `web/src/app.tsx` fed each shell hook a hand-picked spread of the hooks before it (`usePhoneNav({ ...A, ...N, ...B, ... })`), destructured about 110 names, and drew both fronts in one function of about 630 lines. The phone got one bag of props (`PhoneProps`, built in `app.tsx`) and handed it whole to every screen and sheet, while the desktop got the same data as separate props.

1. `app-shell.tsx` `useShell()` calls the hooks in their order, each with everything the hooks before it returned; each hook still names what it reads as its parameter's type. No two hooks return the same name, so the result is the same values as before.
2. `shell-context.tsx` holds the slices both fronts read, each in its own context: the view (the store, profiles, the clock, the filters, this device), nav, the thread commands, the inbox (sections, search, the list's state, the round) and the open thread. `shellSlices()` builds them from the shell; the phone's screens and sheets read them with `useView`, `useNav`, `useCommands`, `useInbox` and `useOpen`, and so does the desktop for the same data.
3. `desktop.tsx` `DesktopApp` is the desktop front, `app-modals.tsx` draws the modal stack, `app-providers.tsx` holds AppProviders. `App` runs `useShell`, provides the contexts and picks the front. `PhoneProps` is gone; `PhoneApp` takes only the slots App fills for it (Settings, the banner, the overlay).

Nothing a person sees changes: the same DOM on both fronts at every size.

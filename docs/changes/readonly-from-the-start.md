# V0.readonly-from-the-start: a new phone is read-only from the step that lets it in, and an older roster never undoes a read-only switch

→ V0.readonly-default, V0.readonly-client (SPEC 5.4). `TestAPasskeyUnlocksAReadOnlyPhoneOnEveryHost` failed once on a busy runner: a new phone was full.

**It was a race in the product, not in the test.** Each change of the roster made the front read the roster's clients and apply their switches to its own store. Reading and applying were two steps. When a phone was let in, the roster first got its sign-in and then its switch, and this could happen:

1. The roster lists the new phone, with no switch. The front reads that.
2. The approval switches the phone to read-only, in the store and in the roster.
3. The front applies what it read in step 1. The store goes back to full, and tells the roster so as if the owner had pressed it: a signed `client-full`, later than the `client-readonly`, for every install.

The phone then stayed full on every host until the owner switched it. A switch the owner made in Settings could be undone in the same way. With a delay in step 2 and one between steps 1 and 3 the test failed 3 of 3 runs with the same message, and the phone was still full 3 s later.

There was a second, shorter gap: the phone was let in first and switched after, so a request in between had full access.

1. **One at a time.** A switch made here, with the telling of it, and a round of reading the roster and applying it exclude each other (`session.Store.SyncReadOnly`). What the roster answers so already has every switch this install made. The round runs beside the roster's change, not inside it, since that change can be the switch being told.
2. **Let in read-only.** Whether the phone is a new client is decided, and the switch made, in the step that lets it in, before the device is saved and before anyone is told. This holds for a code, for Allow in Settings and for a sign-in link.
3. The test's message prints `readOnly` and `lock` instead of the first 300 characters of the state.

The roster's list of clients elsewhere never holds this install's own sign-ins, so a phone was not mistaken for a known one.

*Tests:* `internal/session` `TestANewPhoneIsNeverSeenFull`, `TestAnOlderRosterNeverUndoesASwitch`; `internal/peerwire` `TestANewPhoneStaysReadOnlyWhileTheRosterChanges`.

# V0.native-offers: a notification of the native apps can carry its answer, and goes away when the thing is handled

→ 5.4, decision 0057 (slice 1, all but quick entry), V0.mac-notify, V0.linux-desktop. Amends decision 0042 (6): a notification action may write, under the rules below.

The situation: a push arrives ("Do I have to do something?"), and "Triage the inbox" without the window. The payload named no question, option or commit, so an app could only open the thread, and a question answered on the phone stayed on the desktop. This is fyrd's side. The apps draw it in changes of their own, and until then nothing the owner sees changes.

1. **An app that says `offers: 1`** in `POST /push/native` gets an offer on each notification: the actions, whether they are every choice there is, whether a typed answer fits, and a neutral text for a locked screen. An app that does not say it gets the bytes it got before.
2. **The front decides what is offered** (the table of decision 0057, section 2) after presence, quiet hours, hidden projects and "finished" have decided that there is a push at all. It refuses an action it did not offer. Merge is offered only when the agent calls it low risk and says what changes, CI is green on that very head, and nothing Fyr knows asks for a look: a sensitive merge or path, a conflict, another ask on the thread, a merge only GitHub can do. The Round's shared merge card has the same rule.
3. **The host checks the head in the same step as the answer.** The press names the ask as `<decision>@<head>`. A host from before this finds no such ask and refuses, where an argument beside the id would have been ignored and the merge done. Merge is not offered at all for a host that does not say `answerAtHead` in its state's `capabilities`.
4. **Handled anywhere is handled here.** The front keeps each notice (host, thread, ask, head, what it offered) and closes it when the thread shows that it no longer stands. The app gets `withdraw`; a notification still waiting in an app's queue is dropped. Notices are stored: one handled while fyrd was down is withdrawn when the host's state is read again.
5. **A press is done once.** Fyr keeps it before sending it, so the same press again, also after a restart, is the same command. When no answer came the app says so (`unsure`) rather than that nothing was sent.
6. **`waiting`** is Your move for a tray or a menu bar: the count, how many threads work, and the first ten rows in the inbox's order with its words. It is sent at connect and on change, at most once a second.
7. **The app acts as the client its window is signed in as** (it sends the window's session cookie when it registers). A read-only client's press is refused with `locked` before anything is sent, but for snooze, which is its own view. An app tied to no client may press nothing. A signed-out client's app is dropped as its other subscriptions are.
8. **Each press is on the thread's log** with `origin: "notification"` and the device, and in fyrd's log. One made in the 5 minutes of an unlock is in the audit trail as any other.

What this is not: a gate against programs of the owner's own user. They can open the owner socket, which already gives them a full session (decision 0028 (6)).

One question answered while the thread asks another withdraws the notification and sends no new one, as no push was sent for a second question before. The row stays in `waiting`.

Tests: `internal/push/offer_test.go`, `internal/front/offers_test.go` (a real host, front and store: answers, merges, restarts between the notification, the press and its answer, an answer elsewhere, read-only, offline), `TestAMergeAnswerAtAHead`.

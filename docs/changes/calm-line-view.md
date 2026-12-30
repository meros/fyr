# V0.calm-line-view: the owner sees who waits for a calm computer, and can move, end or drop an entry

→ amends V0.calm-line (the order), V0.quiet-turns, V0.heavy-queue (the load card), V0.calm-chrome (the phone's strip); SPEC 7.2. Third of three parts of #1316.

**Situation.** The owner sees that heavy jobs wait although the computer does little, or that a thread has said "waiting for a calm computer" for two hours. Until now neither the host's card nor the row said who has the quiet, until when, or what the waiting threads wait for.

**Rule.**

1. **The host's load card has the section "Waiting for a calm computer"**, the same one on desktop (the rail's card) and phone (the load sheet). It is there only when somebody waits. First comes who has the quiet and until when, or who gets it next, with the number of heavy jobs that wait for it. Then come the waiting threads in their order: what each wants, and why it still waits.
2. **The computer's row says "quiet until 14:05"** while a turn runs, on the rail and in the phone's strip, which shows for that time. It is in ink, not a colour: nothing is wrong. Waiting threads alone do not show there.
3. **Three presses.** *Move first* puts an entry before all others of the line; it still waits for a calm computer, for the charger and for the limits. *End the quiet* lets the held jobs go at once; the thread hears that the owner ended it early. A quiet that is only being cleared for goes back to its place in the line, and the next try is 10 min later. *Drop* (a second press confirms) removes the thread's wait; the agent is told, as with any watch the owner cancels.
4. **Nothing pops up** (U26). A new answer changes words and order in place, and takes no focus.
5. **`calm` in `GET /api/load`** is the line, absent when it is empty, so an older client shows what it did. The command is `host.calmLine {thread, action}`.

*Tests:* `internal/calmline` (the order), `internal/engine` `TestOwnersViewOfTheCalmLine`, `web/test/calm-line.test.ts`.

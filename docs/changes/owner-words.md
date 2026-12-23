# V0.owner-words: the owner reads what goes on, never the machine's text for it

→ V0.21 (the activity line), V0.watch-waits, V0.wakeups-via-watch, V0.195, V0.merge-brief, V0.notification-polish, V0.catch-up, V0.stall-dismiss-all, [`INFORMATION.md`](../INFORMATION.md). SPEC 6.2a, 13.1 (U17, U27), 13.5.

Why: each screen was looked at with real data, desktop and phone, in the situations the owner meets. The facts were mostly there, but the wrong one stood first or it was in the host's own code. A moving row read "Running SP=/tmp/…"; a wait read "waits for deploy:prod ok on PR #12"; a merge row said "Merge #12" and nothing of what it changes, although the agent's brief says it in one line; "Since you looked" said "effect"; a stall that had ended stayed red on every screen for a day.

(1) **The rules** stand in `docs/INFORMATION.md`: the principles, what each situation needs at once and one press away, and the level of everything a model says. `CLAUDE.md` points at it, so a later change follows it.

(2) **A command without a description** reads as what it does: "Running tests", "Pushing", "Running replay.mjs", at worst "Running a command" (`core.CommandWords`). It never shows an assignment, a folder or an argument. A background task whose only name is its command reads the same way; the notice that wakes the agent about a quiet one adds the task's id, so the agent still knows which.

(3) **A moving row says what the agent says it does**: `Thread.said`, the first line it last wrote in the live run, before the one tool call that happens to run. It is empty before the agent wrote and when the run ends. The line above the composer keeps the tool call, for someone who watches.

(4) **A wait is in words.** "Waiting for PR #12 to reach prod", "Waiting for CI to pass on PR #12", "Wakes 07:00: Check the soak test". The reason of a wake-up is the first sentence of its note, only when it is the thread's one wait, at most 90 characters, and not when it holds a path, a link or code. The chip keeps the time alone (V0.watch-waits (3)). A snooze reads "until 4 Jan 09:00".

(5) **A merge ask says what it changes** on the row and in the push: the brief's line, else the agent's reason, after "High risk:" or "Sensitive:" when it is.

(6) **The question comes first.** A question longer than 120 characters shows the sentence that asks before its background, on the row and in the push; the card shows it whole. The ask tool tells agents to write it so.

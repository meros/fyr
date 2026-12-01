# V0.settled-message-first: a first message sent by the process observer revives a settled thread

→ SPEC sections 3, 5, 6 and 7; extends V0.settled-self-turn.

After the CLI restarted, `message.sent` with `First` started a run on a settled thread without clearing `Settle`, breaking `thread-settled-run-started`. `message.sent` now clears the settle mark, as `run.started` does.

Test: `TestFirstMessageSentRevivesSettledThread` in `internal/core/settled_self_turn_test.go`.

# V0.thread-send-limit: a thread may send 10 messages per 5 minutes

→ V0.22, V0.202, 5.2, 5.12. *Amends V0.22 and V0.202: `thread_send` allows 10 messages per thread in a sliding 5-minute window instead of 30 an hour.*

Why: 30 messages an hour was too tight for active cross-thread coordination and locked a thread out for up to an hour when hit.

1. **10 per 5 minutes.** `Engine.sendLimit` uses `max: 10, span: 5 * time.Minute` (`engine.sendLimit` in KV, surviving restarts as before). Sustained rate rises 4× (up to 120 an hour), hitting the cap recovers in 5 minutes, and runaway bursts stay bounded to 10 messages in 5 minutes.
2. **Error wording.** Exceeding the window returns `"send limit: 10 messages per 5 minutes per thread"`.

Tests: `internal/engine/threads_tools_test.go` (`TestThreadSendLimit`), `internal/engine/persist_test.go` (`TestThreadToolLimitsSurviveRestart`).

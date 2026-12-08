# V0.flaky-agent-regenerate-title: TestAgentRegeneratesTheTitle waits for Fyr's start title to land before it counts the title calls

→ V0.auto-title, V0.108 (a flaky test is fixed at its root).

(1) **The cause.** The test counts the title calls after the owner's rename and expects the agent's `thread_rename {regenerate: true}` to add none. Fyr's own start title (V0.auto-title) runs in a goroutine (`go e.autoTitle`, `internal/engine/effects.go`) when the harness's agent ends its first run, which it does by itself at no fixed moment. When the run ended before the agent's first regenerate took the thread's title lock, the start title's goroutine waited on that lock (`makeTitle` polls it every 100 ms) and made its call later, after the test's snapshot of the count: 2 calls instead of 1. The engine is right: a call that was asked while nobody had named the thread may still run, and `autoTitleMade` drops its result once the thread has a name. Only the test's count raced. It failed this way once in `pr.yml` on a PR that does not touch titles.

(2) **The fix.** The test waits until the first run has ended and the start title has landed (`TitleAuto` is `start` and the title is the made one) before the agent's first regenerate, so no call of Fyr's is still on its way when it counts. The engine is unchanged.

(3) **Reproduced on demand.** 50 runs beside four busy loops passed before the fix. A 100 ms delay at the top of `autoTitle`, a wait for the run's end before the agent's call and a 300 ms pause after the snapshot made the old test fail with the CI's message (`2 calls`); the new test passes with the same delays, and 50 runs of it beside four busy loops pass.

Tests: `internal/engine/title_test.go` (TestAgentRegeneratesTheTitle).

# V0.bulk-settle-seen-flake: the layout test's V0.162 desktop check waits for the settled rows to leave Seen before it counts them

→ a test only; amends no rule.

**The flake.** On a CI run on a slow runner (calibrated at about 3x), `V0.162 desktop: ⇧E left 5 unpinned Seen rows` failed on a PR that does not touch the inbox. The toast check just before it passed. The test waited for the bulk settle's toast and then counted the rows in Seen right away. The toast comes with the host's reply to `thread.settle` (`took` in `web/src/commands.ts`). The rows leave Seen later, when the stream brings the settled threads' updates: the mock sends each one on a timer after its reply (`put` in `web/src/mock/mock.ts`), as the real host does after it replies. The test passed only when one CDP round trip took longer than that timer.

**How it was confirmed.** We ran the section alone (`FYR_LAYOUT_ONLY='^V0\.162$'`), with a MutationObserver that read the Seen count when the toast first appeared. It read 5 every time, the count in the CI failure. The rows then left by themselves, so the app is right and the test read too early. The old test passed 5 of 5 alone and 5 of 5 beside one busy loop per CPU on a fast machine: the window is only the mock's timer against one round trip, so it fails only on a runner slow enough to stretch that timer.

1. After the toast, the V0.162 desktop check waits until Seen holds no rows and then counts. If the rows never leave, the wait gives up at its budget and the existing check fails with the count it found.

*Amended by V0.passing-states: the check follows the settled rows by id, because "no seen row" holds only until the next thread is marked seen.*

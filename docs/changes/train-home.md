# V0.train-home: the merge train leaves the top of the window for the Changes board, and goes once its PRs have

→ amends V0.merge-train (6) and SPEC 8.4 (What the owner sees).

Why: the top of the window had become a stack of lines (freeze, stall, update, merge train), each one a full-width row above everything. The train line was the only one that never needs the owner's press: a member that breaks the train is its own thread's work, and a passed train's merge asks are already in the inbox. It also stayed for two hours after the train ended, so a train whose PRs had all merged still read "passed; merge in order …" and looked stuck, and a PR blamed by an earlier train kept "train failed" after it merged.

(1) **Home.** The Changes board shows each train above its columns, the same component on desktop and phone (`web/src/train-ui.tsx`): the repo, the train's state, and its PRs in merge order, each with its place (in the gate, passed, breaks it, conflict: rebase after it lands, joins the next train). A PR opens its thread. On the phone a row is 44 px (touch).

(2) **Mark.** While a train runs (waiting for a slot, testing, bisecting), the rail's Changes button carries a small spinner and names the train on hover and to the screen reader. The phone has no rail, so the mark sits on More, which holds Changes, and the Changes item says the train in place of its subtitle. An ended train puts no mark anywhere.

(3) **No top line.** The train line at the top is gone on both fronts. The rule for a top line is now: it needs the owner's press, or something is broken (freeze, a host stall, an update that failed or waits for Restart now).

(4) **Gone when done.** The host keeps an ended train on the fronts only while one of its PRs is still open on the head the train tested (and at most two hours). A PR that merges or closes drops its `train` condition, and a change that ended before this keeps none on load.

(5) **Not interrupting (U26).** The board and the marks appear by themselves and take no focus, open nothing and change nothing the owner types in.

Tests: `TestMergeTrainBisectsAndKeepsOrder` (the train stays while #3 and #4 are open, goes once they merged or closed, and #3's condition goes with its merge); `web/test/train.test.ts` (`liveTrain`, `boardTrains`, `trainMark`, `memberState`); `web/test/layout.e2e.mjs` section V0.train-home (no top line, the rail's and More's mark only while a train runs, the board's block in order and inside the screen, 44 px rows on the phone).

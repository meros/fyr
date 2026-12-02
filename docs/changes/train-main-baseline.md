# V0.train-main-baseline: a merge train blames a PR only when main alone passes the gate

→ SPEC 8.4, V0.merge-train, V0.merge-queue.

**Why.** Bisecting a red train took main alone to pass. When the gate could not run at all on the host (the service's PATH had no `awk` and no `flock`, which `scripts/merge-queue.sh` calls, so each run died in seconds), every prefix failed, down to the first PR alone, and Fyr told that PR's thread it "breaks merge train …, and the train without this PR passes", which was never tested. Two trains in a row blamed a PR that passes the gate on its own. The log showed only `ok=false`, since the gate's output was thrown away.

1. **Main alone, before the first PR is blamed.** When the shortest failing prefix is the first member alone, Fyr runs the gate on main with no PR (`scripts/merge-queue.sh --main`, which builds and gates origin/main and posts no status). When main passes, the first member is the culprit, as before. When main fails, no PR is to blame: none gets `train` fail or is marked as decided, each member's `train` condition is dropped, and the train ends in `error` with "the gate fails on main itself, or could not run on this host".
2. **Hold.** After a gate red on main, the repo forms no train for 30 minutes (`TrainMainRedHold`), so the same red train is not run again every minute.
3. **The reason in the log.** A red or failed gate run logs the last 20 lines of its output beside the `ok=false` line.
4. **No awk in the script; awk and flock on the service's PATH.** `scripts/merge-queue.sh` reads the PR bases and the train's heads with bash's `read`. The NixOS module adds `gawk` and `util-linux` (`flock`, which the gate lock takes) to fyrd's PATH.

Tests: `TestMergeTrainGateRedOnMainBlamesNoPR` (a gate red on every run: main alone is tested, no PR is blamed or marked seen, the train ends in error and the next pass runs nothing; with main green, the first PR is the culprit). `TestMergeTrainBisectsAndKeepsOrder` is unchanged: a prefix passed there, so main alone is not run.

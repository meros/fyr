# V0.train-script-from-main: the merge train runs the gate script from origin/main

→ SPEC 8.4, V0.merge-train, V0.train-main-baseline.

**Why.** Fyr ran `scripts/merge-queue.sh` from the project folder as it stood on disk. On a host whose project folder was a checkout detached at an older commit, that copy still called `awk`, which the service's PATH lacked, so every train died in about 4 seconds, also after V0.train-main-baseline had removed `awk` from the script on main. A fix to the gate script never reached the train until someone moved that checkout.

1. **The script from origin/main.** Before each gate run, Fyr runs `git fetch -q origin main` in the project folder (a failed fetch is logged and the origin/main the clone has is used), writes `git show origin/main:scripts/merge-queue.sh` to a temp file and runs it with the folder as its working directory. The script finds the repo with `git rev-parse --show-toplevel` and builds its own worktree from origin/main, and uses `$0` only in its usage text, so a temp path works.
2. **Which repos, from origin/main too.** A project folder trains when `origin/main:scripts/merge-queue.sh` exists (`git cat-file -e`), not when its working tree holds an executable copy. Checking the working tree would keep the two out of step: a checkout on an old branch without the script would hide a repo whose main has one, and one with a stale copy would keep training a repo whose main dropped it. The check reads only the local ref and is cached per folder, as before.
3. **The reason in the note.** A train that ends in error appends the gate's last three lines to its note (one line, at most 300 bytes), so the owner sees "awk: command not found" without daemon.log.

Tests: `TestTrainRunsTheScriptOnOriginMain` (a temp clone detached at a commit whose script exits 3, while origin/main's passes: the gate passes; a clone whose working tree lacks the script but whose origin/main has it trains; one without a GitHub origin does not). `TestMergeTrainGateRedOnMainBlamesNoPR` checks the gate's last line is in the error note. `TestNoteTail`.

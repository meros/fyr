# V0.train-script-from-main: the merge train runs merge-queue.sh as it is on origin/main

→ V0.merge-queue, V0.merge-train, V0.train-main-baseline. Fyr ran `scripts/merge-queue.sh` from the project folder's working tree. That checkout can sit on an older commit (detached, or on a branch the owner is on). After V0.train-main-baseline fixed the script on main, trains still failed in seconds because the checkout's copy was still the broken one.

1. **The script from main.** Before each gate run, `runTrainScript` fetches `origin main` in the project folder and writes `git show origin/main:scripts/merge-queue.sh` to a temp file. It runs that file, still in the project folder, and removes it afterwards. A failed fetch is logged and the origin/main the clone already has is used. A script missing from origin/main ends the train in `error`.
2. **The opt-in is unchanged.** A repo still opts in to trains by having the script in its checkout.

Tests: `internal/engine/train_script_test.go` (TestTrainRunsTheScriptOnOriginMain: a checkout with a red copy behind an origin/main with a green one).

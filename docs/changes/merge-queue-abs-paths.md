# V0.merge-queue-abs-paths: a test that runs merge-queue.sh from a main checkout

→ V0.merge-queue, V0.train-main-baseline. Every train failed in about 4 s, and bisecting blamed whichever PR came first. One cause: Fyr runs `scripts/merge-queue.sh` in the main checkout, where `git rev-parse --git-common-dir` is the relative `.git`. After `cd` into the train's worktree, `.git` is a file there, so writing `.git/mq-<n>.heads` failed (`Not a directory`). From a worktree the path is absolute, so the script worked when run by hand there.

V0.train-main-baseline made the path absolute and logs the gate's last lines. This change adds the test that would have caught it: `scripts/merge_queue_test.go` (TestMergeQueueFromMainCheckout) runs `merge-queue.sh -n` from a plain clone, with fake gh and nix. It fails on the relative path with the error above.

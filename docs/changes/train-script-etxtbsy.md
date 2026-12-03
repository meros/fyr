# V0.train-script-etxtbsy: the merge train runs its gate script through bash

→ SPEC 8.4, V0.merge-train, V0.train-script-from-main, V0.agent-test-etxtbsy.

**Why.** Since V0.train-script-from-main, fyrd writes `scripts/merge-queue.sh` from origin/main to a temp file (create, write, chmod 755, close) and then execs that file. fyrd forks all the time (agents, `gh`, `git`). A fork made while the temp file's write fd is open inherits that fd until the child execs, and an exec of the file in that window fails with `fork/exec …: text file busy` (golang/go#22315). The train then failed for no reason of its own. The same race made a test flaky (V0.agent-test-etxtbsy), where it reproduced with `go test -count=1000 -parallel=32` beside four busy loops.

1. **bash runs the script.** The gate is `bash <temp file> <PRs…>`, run from the project folder as before. bash is already on disk and only opens the file to read it, which an inherited write fd does not block, so ETXTBSY cannot happen. The temp file is no longer made executable. No retry. The script's shebang is `#!/usr/bin/env bash`, so this changes nothing in how it runs, and it uses `$0` only in its usage text. The script still comes from origin/main (V0.train-script-from-main).
2. **`fyr install` is safe as is.** `install()` in `cmd/fyr/main.go` writes `builds/<stamp>/fyrd` with `os.WriteFile`, which closes the fd before it returns, and only then moves the `current` link. The short-lived CLI starts no child process while it writes, so no fork can hold the fd. The launcher that later execs the new fyrd is a different process. Left unchanged.

Tests: `TestTrainRunsTheScriptOnOriginMain` also checks that the temp script has no exec bit while the gate on it still passes, so the train cannot go back to exec'ing it.

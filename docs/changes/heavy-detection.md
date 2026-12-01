# V0.heavy-detection: the gate finds heavy work behind a script, a make target, a variable or a common gate name, and work that crossed the memory threshold is learned on its first episode

→ V0.144 (1) (the default patterns), V0.164 4.6 and V0.209 (learning after three episodes), V0.freeze-controller, V0.undeclared-hard-learn.

(1) **The cause.** In a week of one host's log the guard froze work that nobody admitted 296 times, against 32 freezes of admitted jobs. So most heavy work that reached the memory limit never went through the heavy-job queue. Its commands fell in a few shapes the gate's patterns did not know:
- a repo's own gate scripts, `yarn smoke`, `yarn check`, `yarn fix`, `yarn lint`, run as such or with `cd x &&` before and a redirect after;
- the tests of one workspace (`yarn workspace @acme/backend test …`) and a monorepo task runner (`yarn turbo run build`);
- a type check started by path (`node_modules/.bin/tsc --noEmit`) or through a variable (`T=…/tsc; $T --noEmit`, `$TSC -p .` in a loop over packages);
- a script named for CI (`scripts/ci-local.sh`);
- one-off measuring scripts (`python3 $S/measure.py`) that no pattern can know.
Learning did not catch them in time: a command was learned after three episodes, and each episode ended in a freeze.

(2) **More default patterns.** Added to the defaults, each matched where the shell runs it, as V0.144 (1) says, so a commit message, a PR title, an `echo` or a `grep` that names them is not a run:
- `yarn`, `pnpm` or `bun` (with or without `run`) `smoke…`, `check…`, `fix`, `lint…`, `typecheck…`, `type-check`, and `npm run` of the same;
- `yarn workspace <name> test…|e2e…|check…|typecheck…|lint…|smoke…`, `yarn workspaces foreach`, `pnpm -r <script>`;
- `turbo [run] <task>` (also through yarn, pnpm or a path), `nx run-many|affected`;
- `tsc` over a project: no file argument, only flags and `-p`/`--project`/`-b` (`tsc src/one.ts` is not heavy);
- `vitest` or `jest` over a whole package: no file argument (`vitest run src/a.test.ts` is not heavy);
- `scripts/…ci….sh`;
- `cargo build`, `cargo clippy`, `cargo nextest`.
A class name may use `$2` and further groups besides `$1`. The wrappers a part loses now include `do`, `then`, `else` and `!`, so the body of a loop or an `if` is matched by its command.

(3) **Variables.** A plain assignment on the line (`T=node_modules/.bin/tsc`, no quote or substitution in its value) is put where the line uses it later (`$T`, `${T}`) before matching. A pattern learned from a command whose program is a variable is trivial: its value differs from one line to the next.

(4) **Inside scripts.** A call whose work is in a file is judged by that work. `yarn X`, `yarn run X`, `pnpm X`, `bun run X`, `npm run X` and `npm test` read the script X of the nearest `package.json` at or above the folder the command runs in; `yarn workspace <name> X` finds the workspace package by its name from the root's `workspaces`. A name that is no script and no built-in is a package binary (`yarn tsc -p .`). `make X`, `make -C dir X` and `$(MAKE) X` in a recipe read the recipe of X and of its prerequisites in that folder's Makefile. The call is heavy when the script or recipe matches a heavy pattern or starts one of the tools a script runs over a package or a repo: tsc, vitest, jest, eslint, playwright test, turbo, next build, vite build, webpack, nx, lerna run, mocha, cargo test/build/clippy, go test, pytest, `yarn workspaces foreach`, `pnpm -r`; or calls another script or target that is, up to four levels deep. Its class is the call as written (`yarn gate`, `npm run types`, `make verify`). The files are read, never run (`make -n` evaluates `$(shell …)`), at most 1 MB each, and kept until their mtime or size changes. The folder is the thread's: its own folder, moved by each `cd` its earlier commands ran (the CLI keeps the shell's folder between calls) and by the `cd`s before the call on the same line; a `cd` to a variable makes it unknown until the next absolute one, and then no file is read.

(5) **Learning on the first episode.** An undeclared episode whose memory crossed the undeclared memory threshold at some reading, or that the guard froze, teaches its command at once (soft, as V0.209 learns), keyed on what `Suggest` makes of the command (the program and its first argument). The next run of it asks for admission. An episode that only crossed the CPU threshold still teaches after `LearnAfter` (3) episodes. The owner's Remove stays final: a removed pattern is not learned again. V0.undeclared-hard-learn's rule holds: an episode past 2 GB learns it hard.

(6) **A learned word is a command, not a word inside one.** A host learned `kill` from an agent's `kill <pid>` taken as an episode's command, and the gate then held `grep -n "a\|killed-job-wake" …` as that class. Three holes, each closed: a process tool (`kill`, `pkill`, `killall`, `ps`, `pgrep`) and a look at the host (`stat`, `du`, `df`, `free`, `uptime`, `which`) are trivial, so they are not learned and a learned one is dropped at load; an escaped separator inside double quotes (`\|`) is blanked like a bare one, so it does not split the line; and a learned pattern ends at a word's end (a space, a separator, a redirect or the end), so `kill` is not `killed`. A pattern the owner added is matched as written.

(7) **Measured.** A replay of the 296 logged freezes of undeclared work against the gate's matcher: before, 9 matched; after (2) and (3), 164 (`yarn smoke` 59, `yarn check` 35, `yarn fix` 27, a workspace's tests 12, `make test` 7, turbo 6, the CI script 10, tsc 4, the rest `yarn lint` and `go test`), and each match read by hand is the run itself, not a word in a message or a pattern. Of the rest, most were not the heavy command itself (a file edit by a python heredoc, a `git commit`, a process command line such as a compiler or a dev server), which (5) learns from the agent's own command instead. (4) needs the repo's files, which the replay does not have; the classes the log names most (`yarn smoke`, `yarn check`, `yarn fix`) are scripts that run turbo, tsc and vitest.

(8) **Not here:** the moment a running Bash call's processes cross the threshold, taking it into the queue as admitted late when there is room. It builds on the one heavy-job queue and follows it.

Tests: `internal/heavy/detection_test.go` (TestHeavyDetectionReplayOfMissedCommands, TestHeavyDetectionQuickAndQuotedAreNot, TestHeavyDetectionLooksInsideScripts, TestHeavyDetectionCallsFollowCd, TestHeavyDetectionLearnsOnTheFirstEpisodeOverMemory, TestHeavyDetectionALearnedWordIsNotAPrefixOrAQuotedWord), `internal/cgroup/undeclared_test.go` (TestHeavyDetectionAnEpisodeOverMemoryIsMarked).

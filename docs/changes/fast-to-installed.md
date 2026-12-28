# V0.fast-to-installed: a merged change is installed a few minutes after its merge: main releases a tree its PR's gate already passed on, and a host on main looks for a release each minute

→ amends V0.126 (3), V0.168 (1), V0.ci-gates (2) and V0.ci-self-hosted (4); decision 0027 (3).

Why: of the time from a prompt to the change running on the host, about 45 minutes after the merge were waits. Main ran the whole gate again (6 to 14 minutes) on the same files the PR's gate had just passed on, and a release then waited for an hourly read of `deployable` and a 10-minute quiet period (18 to 70 minutes). The install itself switches in under a minute.

(1) **Same tree, no second gate.** `pr.yml` ends by keeping an artifact `gate-<tree>`, named by the git tree it tested: the PR merged with main. `test.yml`, on a push to main, asks `scripts/gate-proof.sh` for main's tree. When a green `pr.yml` run of a pull request on a branch of this repository kept that artifact, main scans the history for secrets and publishes. The tree names every file, the tests and `pr.yml` too, so nothing goes untested. When main moved between the PR's run and the merge the trees differ, and main runs the whole gate as before; so it does after a docs-only PR, a merge train or `scripts/ci-local.sh`, for a version, for a run started by hand, and when GitHub cannot say.

(2) **A PR builds what main built.** So that (1) skips no check, `pr.yml` builds `.#fyr`, with the Go tests in the Nix sandbox, instead of `.#fyr-nocheck`. It costs a PR about 50 seconds.

(3) **Each minute, on main.** A host on the channel `main` reads `deployable` each minute (`updateEveryMinutes`): a `git ls-remote`, no API call since V0.173. A host on `stable` or a pinned version still asks hourly, since that is an API call. Reads that fail in a row double the wait, up to an hour. A compare of two commits is kept, since the answer never changes, and a failed one is tried again after 10 minutes, so the faster read spends no more of GitHub's limit.

(4) **A quiet minute.** `updateQuietMinutes` is 1 by default. A burst of merges still restarts Fyr once at most per install and its probation (about 2 minutes), because a new install waits for the last one to end. Both settings in `config.json` win over the defaults.

*The situation (docs/INFORMATION.md):* Settings → Hosts, "up to date", said that Fyr reads the newest release every hour; it now says that Fyr looks by itself.

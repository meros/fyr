# V0.mac-ci-hosted: Fyr.app is built and tested on GitHub's Macs, and a PR that breaks it cannot merge

→ amends V0.mac-ci (3), V0.ci-gates (3) and decision 0037 ("Build").

**Why.** From 20 Nov to 31 Dec no Fyr.app was published, though four PRs changed it. The only Mac runner was a laptop that sleeps. GitHub ends a job that waits 24 hours for a runner, and it removes a self-hosted runner that has not connected for 14 days; since then the repository had no Mac runner at all, and nothing said so: the runs on main read "cancelled", and the check on a PR was advisory. The reason for a runner of one's own was the price of minutes on a private repository. The repository is public now (V0.public-repo), where GitHub's standard runners, the Macs too, cost nothing.

1. **`mac.yml` runs on `macos-15`.** What it builds, signs and publishes is as before (V0.mac-ci). The signing secret is read on GitHub's machine during that job instead of on the laptop. Only a push to main starts it.
2. **`mac-pr.yml` runs there too, and gates the merge.** It runs `swift test` and the whole of `macos/build.sh --dmg`, signed with a certificate it makes for the run, and asks of the result what an installed app asks of an update. It reads no secret. The job is named `Fyr.app`; `(advisory)` is gone, because nothing sleeps any more.
3. **A build that did not run is visible** without a new mechanism: the job no longer waits for a machine, so a fault is a red check on the PR, or a failed run on main.

What a hosted Mac cannot show stays with the owner: notifications, the lock screen and permissions on an installed, signed app.

No rule change in `docs/SPEC.md`.

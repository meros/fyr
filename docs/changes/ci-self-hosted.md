# V0.ci-self-hosted: a PR's gate runs on a self-hosted GitHub Actions runner on a Linux machine of the owner's; the local gate stays as the fallback

→ amends #405 (PRs started no Actions run; scripts/ci-local.sh posted `local/test`). 
1. **Why.** Self-hosted minutes cost nothing on a private repo, so PRs can run on GitHub again. The local gate on the owner's workstation competed with the owner's work and with agents (load 40–70 on 20 Nov; gates at nice 19 starved the layout test into timeouts). The runner's machine ran the whole `make test` in 140 s idle, against 133–329 s on the laptop.
2. **The runner** (defined in the owner's host configuration, outside this repo): one runner for `meros/fyr`, labels `self-hosted`, the machine's name and `nix`, a dynamic user, one job at a time, CPUWeight 50 and MemoryHigh 5 GB / MemoryMax 6 GB so the box's other services keep their share; nix, git, make and Chromium as `google-chrome` on its PATH.
3. **The workflow** `.github/workflows/pr.yml`: on `pull_request`, `runs-on: [self-hosted, <the machine's name>]`, `make test` and gitleaks over the PR's commits, the same as `scripts/ci-local.sh`; a newer push cancels the older run. Fyr's merge ask waits for its check as for any check.
4. **Main: every push, not hourly**. `test.yml` runs on each push to main on the same runner: gitleaks over the history, `make test` with the layout timing budgets, `nix build.#fyr`, then the signed release. The Nix install and cache steps are gone (the server has nix and a warm store). Runs queue; a newer push replaces a waiting run, so the newest main is what is released. The release key (`FYR_RELEASE_KEY`) is now used on the runner during that step.
5. **Fallback.** `scripts/ci-local.sh` is the fallback for a PR when the runner is down; its `local/test` counts the same.
6. **Safety.** A self-hosted runner runs whatever a workflow says. Since V0.public-repo the repository is public: a fork PR runs nothing until the owner approves it, and the job skips fork PRs.

*Amended by V0.fast-to-installed: a push to main whose tree a PR's gate passed on goes straight to the release.*

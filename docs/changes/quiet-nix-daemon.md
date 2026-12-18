# V0.quiet-nix-daemon: background Nix commands that delegate builds to nix-daemon count as quiet only after an hour, not after 5 min

→ V0.quiet-remote-wait, V0.195 (3) and (4). Amends V0.quiet-remote-wait (1): which background commands get `QuietRemoteAfter`.

**What was seen.** Over 24 h, 5 of 6 quiet-wait wakes were false positives on background Nix commands across three threads (`nix build` × 3, `nix flake check` × 1, `nix develop -c cargo test` × 1). Each command delegated evaluation and compilation to `nix-daemon.service` in a separate cgroup, leaving the thread's own cgroup near 0 CPU for more than 5 min. Every wake spent a turn only for the agent to confirm builders were still running and leave the command alone.

**The rule.**

1. **Daemon-delegated Nix commands** are treated like remote waits by `core.RemoteWait`: `nix build`, `nix flake check`, `nix develop`, `nix shell`, `nix run` (with any intervening Nix flags such as `--extra-experimental-features`, `--option`, `-L`, `--impure`), `nix-build`, `nix-shell`, `nixos-rebuild`, and `nh` (`os`, `home`, `darwin`, `clean`). `internal/agent/turn.go` evaluates `core.RemoteWait` on the Bash tool call's `command` input rather than `Task.Description` (which is often prose), setting `remoteWait` when the task starts.
2. **Quiet window.** Such tasks use `QuietRemoteAfter` (1 h) instead of `QuietAfter` (5 min), matching V0.quiet-remote-wait.
3. **Unchanged.** Ordinary local commands, non-building Nix queries (`nix eval`, `nix flake metadata`, `nix store path-info`), paths or filenames that merely mention `nix-build` or `nh`, and hand-written local polling loops (`until …; do sleep 5; done`) keep the 5 min `QuietAfter` count. Once-per-task wakes stay (V0.195 (4)).

Tests: `internal/core/quietwait_test.go` (`TestRemoteWaitNixDaemon`), `internal/engine/quietwait_test.go` (`TestNixDaemonBuildIsToldMuchLater`).

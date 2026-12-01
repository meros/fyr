# V0.root-user-scope: a root Run card reaches the owner's polkit agent when Fyr runs as a system service

→ V0.149 (4). *Amends V0.149 (4): how pkexec starts, and when the host says a root prompt cannot show.*

**Why.** pkexec's polkit subject is its parent process, which was fyrd. polkitd asks the agent of the subject's login session or, failing that, of the display session of the subject's owner uid, and systemd reads that uid from the cgroup: the slice must be `user-UID.slice`. A fyrd that runs as a system service (`system.slice/fyr.service`, or a slice of its own) has neither. So polkit found no agent, pkexec fell back to its text agent, found no terminal and exited 127 on every Run as root, while the host still said that a prompt could show, because an agent process was running.

(1) **pkexec starts in the owner's user scope.** On Linux, when fyrd's cgroup has no owner uid that is its own uid, and systemd-run and the user manager's bus (`/run/user/UID/bus`) exist, a root press runs `env XDG_RUNTIME_DIR=… DBUS_SESSION_BUS_ADDRESS=… systemd-run --user --scope --quiet --collect -- sh -c '"$@"; exit $?' sh pkexec env --chdir=<dir> PATH=<path> bash -euo pipefail -c <script>`. The shell between stays the parent: `; exit $?` keeps it from exec-ing pkexec. pkexec's parent is then in `user-UID.slice`, and polkit asks the agent of the owner's graphical session. Elsewhere (fyrd in the owner's session or user manager, or no cgroup v2) pkexec runs directly, as before. The password and the rule are polkit's, unchanged.

(2) **Stop is unchanged.** `systemd-run --scope` execs in place, so the scope runs in the press's process group, and Stop and the time limit kill the shell and pkexec as before. Once pkexec runs the script as root, the owner's processes could not kill it before either. An empty scope is collected.

(3) **The host tells the truth.** When fyrd is outside the owner's sessions and cannot start the user scope (no systemd-run, no user manager), the root prompt is off with the reason "Fyr runs outside your login session and cannot start pkexec in your user manager (systemd-run --user), so polkit has no agent to ask", even when an agent process runs.

Tests: `internal/engine/runrequest_test.go` (`TestCgroupOwner`, `TestRootScope`: the argv in each case, `TestRootPromptNoSession`).

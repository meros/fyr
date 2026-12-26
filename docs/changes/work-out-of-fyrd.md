# V0.work-out-of-fyrd: a project's code that fyrd starts runs in the agents' slice, not in fyrd's own cgroup

→ amends V0.agent-folder-env, V0.run-folder-env, V0.merge-train and V0.agy-quota-background (2) (its probe scope, now also for work); uses V0.agents-unit and V0.probe-scope.

Why: a shared compile server was found in `fyr.service`, and it wrote most of what that unit wrote to the disk. A folder's `.envrc` loads a dev shell, and the shell's hook started the server. fyrd runs `direnv export json` before each agent start, in its own cgroup, and a daemon stays in the cgroup it starts in. So the compilers of every thread that used the server ran at the interactive weight, outside the agents' budget, beside the owner's programs. Other commands that run a project's code started there too.

1. **What is placed.** `Tree.WorkPlace` places these commands, and the engine gets it as `AgentDeps.Place`:
   - the `.envrc` of a folder, read before an agent starts;
   - a Run card or script action that is not root, and a stage probe;
   - the merge train's gate, which builds and tests a whole repository;
   - the git calls that make a change's or a handover's worktree, fetch PR heads, or make a removed worktree again. They run the repository's hooks and git's own upkeep.
2. **Where.** In the scope layout each command gets a scope of its own, `fyr-agent-probe-work-<pid>-<n>.scope` in `fyr-agents.slice`, at a thread's CPU weight. The polkit rule already allows the name. In the unit layout they share `agents/self-deploy/`. Without a cgroup tree (macOS) nothing changes.
3. **A daemon that outlives a thread.** The scope is no thread's (V0.probe-scope), so the end or the freeze of a thread does not take a shared server with it. It ends with `fyr.service`, as before. A server that an agent starts itself is in that thread's cgroup, as before.
4. **A root Run card is not placed here.** Its `pkexec` keeps the scope `RootArgv` gives it, where polkit finds the owner's session.
5. **A hook's daemon does not hold up the agent.** When a daemon kept direnv's output open, the read waited for it with no limit. It now ends 5 s after direnv does and uses what direnv printed. A read or a gate that runs out of time ends its whole process group.

Not placed: git reads that run no hook, and the provider CLIs' own short calls. A scope costs about 35 ms on an idle host. A server that already runs in `fyr.service` stays there until it ends.

What the owner reads does not change.

Tests: `internal/engine/place_test.go` (TestFolderEnvDaemonIsNotInFyrdsCgroup, with a direnv that leaves a daemon in a real cgroup; TestProbeRunsWhereItIsPlaced, TestRunCardRunsWhereItIsPlaced, TestMergeTrainGateRunsWhereItIsPlaced, TestWorktreeHookRunsWhereItIsPlaced), `internal/cgroup/probe_scope_test.go` (TestWorkPlaceIsAScopeOfNoThread), `internal/cgroup/workplace_linux_test.go` (TestWorkPlaceInTheUnitLayoutIsNoThreadsGroup), `internal/sweep/worktrees_test.go` (TestWorktreeSweepRestoreMakesARemovedWorktreeAgain).

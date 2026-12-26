# V0.agent-folder-env: an agent process starts with its folder's allowed direnv environment

→ V0.run-folder-env, V0.agent-env.

(1) **What happened.** `fyrd` runs as a service without an interactive shell, so agent processes inherited `fyrd`'s plain service environment rather than the workspace's `.envrc` (cloud credentials such as `CLOUDSDK_CONFIG`, git author identity, and `PATH` entries from `shell.nix`). Run cards and playbook probes already loaded the folder's direnv (`V0.run-folder-env`), and Claude Code could mask the gap through a user `SessionStart` hook writing to `CLAUDE_ENV_FILE`, but CLIs without an env-file hook (such as `agy`) started without the folder's direnv at all.

(2) **The change.** When starting a thread's agent process, `engine.FolderVars` checks whether the thread's working directory (or an ancestor) has an `.envrc` allowed by `direnv status --json` and, if so, reads `direnv export json` (with `fyrd`'s launcher variables and any inherited `DIRENV_*` state stripped from `direnv`'s input environment). The exported variables are applied to the agent process in precedence order:
1. `fyrd`'s environment, minus launcher variables, the adapter's `CredentialVars`, and any variables unset (`null`) by `.envrc`;
2. the folder's direnv exports, minus launcher variables and the adapter's `CredentialVars` (so an `.envrc` that exports `CLAUDE_CONFIG_DIR` or API keys cannot override Fyr's profile configuration);
3. host job-limit hints (`JobEnv`);
4. the provider profile's own `Env`, and finally the adapter's auth and endpoint variables.

Without `direnv`, without an `.envrc`, with an unallowed or denied `.envrc`, or if `direnv` fails or times out, the agent starts with `fyrd`'s environment as before. Fyr never allows an `.envrc` itself. One-shot system print jobs (titles, approval judge, search) stay unaffected.

Tests: `internal/engine/folderenv_test.go` (`TestFolderVarsExportsOnlyAnAllowedEnvrc`, `TestFolderVarsRealDirenv`); `internal/agent/folderenv_test.go` (`TestAgentFolderEnvPrecedenceAndIsolation`, `TestAgentFolderEnvReachesSubprocess`).

*Amended by V0.work-out-of-fyrd: the `.envrc` runs in the agents' slice, not in fyrd's cgroup.*

# V0.heavy-nix-and-pre-push: recognise `nix flake check` (and Nix build flags/`nix-build`) and `git push` commands that trigger heavy `pre-push` hooks

→ V0.144 (1) (default heavy patterns), V0.heavy-detection (2) and (4) (default patterns and looking inside repo scripts).

**The cause.** Two shapes of heavy builds and tests bypassed the heavy-job queue and collided with admitted jobs on the same host:
- `nix flake check` (and `nix` builds invoked with flags before the subcommand, or legacy `nix-build`) missed the default `nix build` pattern.
- `git push` in repositories with a heavy `pre-push` hook (for example a `.githooks/pre-push` running `cargo test`, soak tests, and `cargo build --release`) bypassed admission because `Scripts` only inspected `package.json` and `Makefile`, and `git` is trivial so undeclared learning never learns `git push` host-wide (nor should it, since `git push` is light in repos without a heavy hook).

(1) **Nix patterns.** Default patterns now match:
- `nix` followed by optional Nix flags (`-L`, `--impure`, `--extra-experimental-features …`, `--option <k> <v>`, etc.) and `build` → class `nix build`;
- `nix` followed by optional Nix flags, `flake`, optional flags, and `check` → class `nix flake check`;
- `nix-build` → class `nix-build`.
Lightweight `nix flake` subcommands (`metadata`, `show`, `info`, `lock`, `update`, `init`, `new`) and `nix eval` remain non-heavy. The same Nix patterns and `cargo check` / toolchain-prefixed `cargo +<tc> …` are also matched in `Inner` for scripts and hooks. `wrap` also strips leading `if` and `elif` so conditional test invocations inside scripts and hooks (`if ! cargo test; then …`) match.

(2) **Git `pre-push` hooks.** `Scripts.Find` (used by `Matcher.MatchIn`) inspects `git push` commands (including global flags such as `-C <dir>`, `-c core.hooksPath=<path>`, `--git-dir`, `--work-tree`, and `/path/to/git`), skipping pushes with `--no-verify` (unless overridden by a later `--verify`) or `-h`/`--help`.
- It resolves the repository's `.git` directory or linked worktree `.git` file (`gitdir:` and `commondir`), reads `core.hooksPath` from `-c`, `config.worktree`, or `config` (falling back to `<commonDir>/hooks`), and checks whether `<hooksDir>/pre-push` exists as an executable regular file (plus `<parent>/pre-push` for Husky v9 `.husky/_` shims).
- Comment lines, heredoc bodies and unquoted inline `#` comments are stripped and backslash continuations joined before matching the hook body with `heavyBody` in the working tree root. Local shell scripts invoked by a hook, Makefile, or package script (or run directly via `./…`, `scripts/…`, `bash <file>`, `sh <file>`, `. <file>`, `source <file>`) are inspected up to `maxDepth`, skipping binary files and files over 1 MB. All file reads are cached by path, mtime and size, and the executable bit is re-checked on each lookup.
- When the `pre-push` hook runs heavy work, `MatchIn` returns class `git push` and the `git … push` command prefix (quotes trimmed) as the process-matching text. A `git push` in a repository with no executable `pre-push` hook, or with a lightweight hook, returns no match.

Tests: `internal/heavy/nix_prepush_test.go` (`TestHeavyNixFlakeAndFlags`, `TestHeavyGitPrePushHook`).

*Amended by V0.format-not-heavy: formatters are trivial, and `bash -n` runs nothing.*

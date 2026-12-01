# V0.ci-docs-only-hosted: a PR that changes only Markdown runs its gate on a GitHub-hosted runner, not on the self-hosted one

→ amends V0.ci-self-hosted (where `pr.yml`'s `test` runs); builds on V0.ci-skip-proven-head.

Why. A decision or spec PR waited in the same queue as code PRs for the one self-hosted runner. It then spent about 8 min there on `make test-ci` and the Nix packages, which a Markdown change cannot break apart from two tests. Few PRs are docs-only (about 2% of a week's runs), but each one was a full slot taken while code PRs waited.

(1) **A `scope` job on a GitHub-hosted runner** (`ubuntu-latest`, seconds) lists the PR's files against its base. The PR is docs-only when it changes at least one file and every file it changes ends in `.md`. Any other file, including `pr.yml` itself or `docs/changes_test.go`, runs the full gate.

(2) **`test` keeps its name and picks its runner from `scope`.** A docs-only PR runs `test` on `ubuntu-latest`, so Fyr and the merge ask read the same `test` check as before, and it passes or fails. It is never skipped. Every other PR runs `test` on the self-hosted runner as before.

(3) **What the docs-only path checks:**
   - the Go tests that read the docs: package `docs` (the change log's rules) and `TestSpecListsTheTools` (SPEC 5.12 lists every tool);
   - gitleaks over the PR's commits, with the same version as the flake's nixpkgs (8.30.1), downloaded from its release and checked against its SHA-256.

(4) **A fork's PR** still runs neither job: both carry the same-repository `if`, and the closed event skips both (V0.ci-cancel-on-close).

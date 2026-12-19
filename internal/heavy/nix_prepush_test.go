// V0.heavy-nix-and-pre-push: default Nix flake/flag patterns and git pre-push
// hook inspection in Scripts.
package heavy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeavyNixFlakeAndFlags(t *testing.T) {
	m := Default()
	for cmd, want := range map[string]string{
		"nix flake check":                                 "nix flake check",
		"nix flake check --no-build":                      "nix flake check",
		"nix flake check -L --keep-going 2>&1 | tail -20": "nix flake check",
		"nix -L flake check":                              "nix flake check",
		"nix --extra-experimental-features 'nix-command flakes' flake check": "nix flake check",
		"nix --option cores 4 --impure flake check":                          "nix flake check",
		"nix flake --impure check":                                           "nix flake check",
		"timeout 900 nix flake check > /tmp/check.log 2>&1":                  "nix flake check",
		"nix -L build .#app":                                                 "nix build",
		"nix --extra-experimental-features 'nix-command flakes' build .#app": "nix build",
		"nix --option sandbox false build .#app":                             "nix build",
		"nix-build release.nix -A app":                                       "nix-build",
		"cargo +nightly test":                                                "cargo test",
		"cargo +stable build --release":                                      "cargo build",
		"if ! cargo test; then exit 1; fi":                                   "cargo test",
		"nix flake metadata":                                                 "",
		"nix flake show":                                                     "",
		"nix flake info":                                                     "",
		"nix flake lock":                                                     "",
		"nix flake update":                                                   "",
		"nix flake init":                                                     "",
		"nix eval .#packages.x86_64-linux.default.name":                      "",
		`git commit -m "nix flake check passes"`:                             "",
		`echo "nix flake check"`:                                             "",
		`grep "nix flake check" Makefile`:                                    "",
	} {
		if got := m.Class(cmd); got != want {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
	}
	if KindOf("nix flake check") != "test" {
		t.Fatalf("KindOf(nix flake check) = %q, want test", KindOf("nix flake check"))
	}
	if KindOf("nix-build") != "build" {
		t.Fatalf("KindOf(nix-build) = %q, want build", KindOf("nix-build"))
	}
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeExec(t *testing.T, path, body string) {
	t.Helper()
	write(t, path, body)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestHeavyGitPrePushHook(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	// 1. Repo with core.hooksPath = .githooks and a heavy pre-push hook, plus a linked worktree.
	repo := filepath.Join(root, "acme")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "-q", "-b", "main")
	write(t, filepath.Join(repo, "README.md"), "hi\n")
	writeExec(t, filepath.Join(repo, ".githooks", "pre-push"), "#!/usr/bin/env bash\nset -euo pipefail\ncargo test\ncargo build --release\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "init")
	runGit(t, repo, "config", "core.hooksPath", ".githooks")

	wt := filepath.Join(repo, ".claude", "worktrees", "feat")
	runGit(t, repo, "worktree", "add", "-q", wt, "-b", "feat")
	sub := filepath.Join(wt, "crates", "core")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	// 2. Repo with default .git/hooks/pre-push delegating to a local script.
	deleg := filepath.Join(root, "deleg")
	if err := os.MkdirAll(deleg, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, deleg, "init", "-q", "-b", "main")
	writeExec(t, filepath.Join(deleg, "scripts", "check.sh"), "#!/bin/sh\nnix flake check\n")
	writeExec(t, filepath.Join(deleg, ".git", "hooks", "pre-push"), "#!/bin/sh\nset -e\n./scripts/check.sh\n")

	// 3. Repo with Husky v9 (.husky/_ shim + .husky/pre-push without +x).
	husky := filepath.Join(root, "husky")
	if err := os.MkdirAll(husky, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, husky, "init", "-q", "-b", "main")
	runGit(t, husky, "config", "core.hooksPath", ".husky/_")
	writeExec(t, filepath.Join(husky, ".husky", "_", "pre-push"), "#!/usr/bin/env sh\n. \"$(dirname \"$0\")/h\"\n")
	write(t, filepath.Join(husky, ".husky", "pre-push"), "yarn check\n")

	// 4. Repo with a lightweight hook containing only comments mentioning heavy tools.
	light := filepath.Join(root, "light")
	if err := os.MkdirAll(light, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, light, "init", "-q", "-b", "main")
	writeExec(t, filepath.Join(light, ".git", "hooks", "pre-push"), "#!/bin/sh\n# disabled; cargo test && cargo build --release\necho ok # ; pytest\n")

	// 5. Repo with no pre-push hook at all.
	plain := filepath.Join(root, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, plain, "init", "-q", "-b", "main")

	m := Default()
	for _, tc := range []struct {
		name      string
		dir, cmd  string
		wantClass string
		wantText  string
	}{
		{"main repo", repo, "git push origin main", "git push", "git push"},
		{"linked worktree", wt, "git push -u origin feat 2>&1 | tail -5", "git push", "git push"},
		{"subdir of worktree", sub, "git push origin feat", "git push", "git push"},
		{"git -C from elsewhere", root, "git -C " + wt + " push origin feat", "git push", "git -C " + wt + " push"},
		{"cd then push", root, "cd " + wt + " && git push origin feat", "git push", "git push"},
		{"commit then push", wt, `git commit -m "fix" && git push origin feat`, "git push", "git push"},
		{"dry-run still runs hook", wt, "git push --dry-run origin feat", "git push", "git push"},
		{"no-verify bypasses hook", wt, "git push --no-verify origin feat", "", ""},
		{"verify after no-verify re-enables", wt, "git push --no-verify --verify origin feat", "git push", "git push"},
		{"help is not heavy", wt, "git push --help", "", ""},
		{"-c hooksPath=/dev/null disables", wt, "git -c core.hooksPath=/dev/null push origin feat", "", ""},
		{"-c hooksPath enables on plain repo", plain, "git -c core.hooksPath=" + filepath.Join(repo, ".githooks") + " push origin main", "git push", "git -c core.hooksPath=" + filepath.Join(repo, ".githooks") + " push"},
		{"default hooks delegating to script", deleg, "git push origin main", "git push", "git push"},
		{"husky v9 shim", husky, "git push origin main", "git push", "git push"},
		{"lightweight hook with comments", light, "git push origin main", "", ""},
		{"plain repo with no hook", plain, "git push origin main", "", ""},
		{"git status is not push", wt, "git status", "", ""},
		{"git commit is not push", wt, `git commit -m "git push"`, "", ""},
		{"direct run of heavy hook script", repo, "./.githooks/pre-push", ".githooks/pre-push", "./.githooks/pre-push"},
		{"bash run of heavy script", deleg, "bash scripts/check.sh", "scripts/check.sh", "bash scripts/check.sh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			class, text := m.MatchIn(tc.dir, tc.cmd)
			if class != tc.wantClass || (tc.wantText != "" && text != tc.wantText) {
				t.Fatalf("MatchIn(%q, %q) = (%q, %q), want (%q, %q)", tc.dir, tc.cmd, class, text, tc.wantClass, tc.wantText)
			}
		})
	}

	// Non-executable hook is ignored by git (even after being cached as executable).
	hookFile := filepath.Join(wt, ".githooks", "pre-push")
	if err := os.Chmod(hookFile, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.MatchIn(wt, "git push origin feat"); got != "" {
		t.Fatalf("non-executable pre-push hook matched %q", got)
	}
	if err := os.Chmod(hookFile, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.MatchIn(wt, "git push origin feat"); got != "git push" {
		t.Fatalf("re-enabled pre-push hook: got %q, want git push", got)
	}

	// Editing the hook to be lightweight invalidates the cache.
	writeExec(t, hookFile, "#!/bin/sh\necho ok\n")
	later := time.Now().Add(time.Minute)
	os.Chtimes(hookFile, later, later)
	if got, _ := m.MatchIn(wt, "git push origin feat"); got != "" {
		t.Fatalf("edited lightweight hook matched %q", got)
	}

	// Non-shell scripts (python/node shebang), binaries, and recursive scripts do not false-positive or loop.
	writeExec(t, filepath.Join(plain, "scripts", "tool.py"), "#!/usr/bin/env python3\nprint('cargo test')\n")
	writeExec(t, filepath.Join(plain, "scripts", "bin"), "\x7fELF\x00cargo test\n")
	writeExec(t, filepath.Join(plain, "scripts", "loop.sh"), "#!/bin/sh\n./scripts/loop.sh\n")
	for _, cmd := range []string{"./scripts/tool.py", "./scripts/bin", "./scripts/loop.sh"} {
		if got, _ := m.MatchIn(plain, cmd); got != "" {
			t.Fatalf("%q matched %q, want none", cmd, got)
		}
	}
}

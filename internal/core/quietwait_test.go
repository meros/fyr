package core

import "testing"

// V0.quiet-remote-wait: the shapes of the 25 Nov waits, and local waits that
// keep the short count.
func TestRemoteWait(t *testing.T) {
	t.Parallel()
	remote := []string{
		"deploy-status --env production --wait 498ebcb9 2>&1 | tail -3",
		"cd /src/acme && timeout 5400 deploy-status --workload web --wait=252418bb 2>&1 | tail -5",
		"run-brief --commit 498ebcb9 --wait 2>&1 | tail -8",
		"timeout 900 gh run watch 45174876684 -R acme/infra --interval 60 >/dev/null 2>&1; gh run view 45174876684 --json status",
		"gh pr checks 12 --watch --interval 60",
		"kubectl -n acme wait --for=condition=complete --timeout=7000s job/collect 2>&1 | tail -2",
		"kubectl rollout status deploy/web -n acme",
		`timeout 1700 bash -c "until gcloud run services describe web --format='value(image)' | grep -q abc; do sleep 60; done"`,
		"while ! curl -fs https://example.com/healthz; do sleep 30; done",
	}
	for _, c := range remote {
		if !RemoteWait(c) {
			t.Errorf("not a remote wait: %s", c)
		}
	}
	local := []string{
		"until false; do sleep 15; done",
		"until [ -f out/done ]; do sleep 5; done",
		"while kill -0 1234; do sleep 10; done",
		"make test 2>&1 | tail -20",
		"gh pr view 12 --json state",
		"kubectl get pods -n acme",
		"npm run build -- --watch",
		"",
	}
	for _, c := range local {
		if RemoteWait(c) {
			t.Errorf("read as a remote wait: %s", c)
		}
	}
}

// V0.quiet-nix-daemon: background Nix commands delegate builds to nix-daemon
// in a separate cgroup, so they get QuietRemoteAfter; local loops and paths
// that merely contain nix-build or nh keep QuietAfter.
func TestRemoteWaitNixDaemon(t *testing.T) {
	t.Parallel()
	nixCmds := []string{
		"nix build",
		"nix build .#fyr .#fyr-desktop",
		"cd /home/meros/rusty-teams && nix build .#default 2>&1 | tail -20",
		"NIXPKGS_ALLOW_UNFREE=1 nix build --impure .#app",
		"timeout 3600 nix build .#app",
		"nix -L build .#app",
		"nix --extra-experimental-features 'nix-command flakes' build .#app",
		`nix --extra-experimental-features "nix-command flakes" flake check`,
		"nix --option warn-dirty false --option substituters 'https://cache.nixos.org https://nix-community.cachix.org' build .#app",
		"nix flake check",
		"nix flake check --all-systems 2>&1 | tail -20",
		"nix flake --impure check",
		"nix develop -c cargo test",
		"nix develop --command make test",
		"nix develop .#dev -c go test ./...",
		`bash -c "nix develop -c cargo test"`,
		"nix shell nixpkgs#ripgrep -c rg foo",
		"nix run .#app -- --flag",
		"nix-build",
		"nix-build -A foo release.nix",
		`nix-shell -p cargo --run "cargo test"`,
		"nixos-rebuild build --flake .#laptop",
		"sudo nixos-rebuild switch --flake .",
		"nh os build .",
		"nh os switch --ask",
		"nh --verbose home switch",
		"nh darwin build",
		"nh clean all",
	}
	for _, c := range nixCmds {
		if !RemoteWait(c) {
			t.Errorf("nix daemon command not read as remote wait: %s", c)
		}
	}
	local := []string{
		"until [ -f /tmp/nix-build ]; do sleep 5; done",
		"until [ -f /tmp/nix-build-done ]; do sleep 5; done",
		"until grep -q nix build.log; do sleep 5; done",
		"cat nix-build.log",
		"echo nix-shell-env",
		"nix eval .#foo",
		"nix flake metadata",
		"nix store path-info .#foo",
		"cd /home/meros/nh && until false; do sleep 5; done",
		"echo nh && until false; do sleep 5; done",
		"until false; do sleep 5; done",
		"cargo test",
	}
	for _, c := range local {
		if RemoteWait(c) {
			t.Errorf("local command read as nix daemon remote wait: %s", c)
		}
	}
}

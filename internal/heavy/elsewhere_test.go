package heavy

import "testing"

func TestDaemonClient(t *testing.T) {
	for cmd, want := range map[string]bool{
		"nix flake check -L":                                           true,
		"/nix/store/abc-nix-2.24/bin/nix build .#default":              true,
		"nix --extra-experimental-features 'nix-command flakes' build": true,
		"nix -L flake check --impure":                                  true,
		"nix-build -A tests":                                           true,
		"nix-store --realise /nix/store/x.drv":                         true,
		"nix develop --command make test":                              false,
		"nix run .#app":                                                false,
		"nix shell nixpkgs#hello --command hello":                      false,
		"bash -c nix flake check -L 2>&1 | tail -20":                   false,
		"cargo build":                                                  false,
	} {
		if got := DaemonClient(cmd); got != want {
			t.Errorf("DaemonClient(%q) = %v, want %v", cmd, got, want)
		}
	}
}

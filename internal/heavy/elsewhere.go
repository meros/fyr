package heavy

import "regexp"

// daemonClient matches the command line of a nix client whose builds run in
// nix-daemon (root's, outside the agents' slice): `nix build`,
// `nix flake check`, `nix-build`, `nix-store --realise`. Not `nix develop`,
// `nix shell` or `nix run`: their commands run in the client's cgroup.
var daemonClient = regexp.MustCompile(`^(?:\S*/)?(?:` +
	`nix` + nixFlags + `\s+(?:build|flake` + nixFlags + `\s+check)\b` +
	`|nix-build\b` +
	`|nix-store` + nixFlags + `?\s*(?:--realise|-r)\b)`)

// DaemonClient says cmdline is a nix client whose builds run under
// nix-daemon, so its own process holds little of the work's memory.
func DaemonClient(cmdline string) bool { return daemonClient.MatchString(cmdline) }

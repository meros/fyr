package guard

import (
	"strings"
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

func TestElsewhereJob(t *testing.T) {
	nix := func(c string) bool { return strings.HasPrefix(c, "nix flake check") }
	shell := resource.WorkUnit{PID: 1, RSS: 4 << 20, Command: "bash -c nix flake check -L | tail"}
	client := resource.WorkUnit{PID: 2, RSS: 900 << 20, Command: "nix flake check -L"}
	cargo := resource.WorkUnit{PID: 3, RSS: 2 << 30, Command: "cargo bench"}
	for _, c := range []struct {
		name  string
		procs []resource.WorkUnit
		want  bool
	}{
		{"the client and its shell", []resource.WorkUnit{shell, client}, true},
		{"a compiler beside the client", []resource.WorkUnit{shell, client, cargo}, false},
		{"no client", []resource.WorkUnit{shell, cargo}, false},
		{"nothing read", nil, false},
	} {
		if got := ElsewhereJob(c.procs, nix); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// SPEC 0.5 V0.45: where a profile's CLI keeps its sessions.
func TestConfigDirPath(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	h, _ := os.UserHomeDir()
	cases := []struct {
		p    Profile
		want string
	}{
		{Profile{ConfigDir: "/x", Env: []string{"CLAUDE_CONFIG_DIR=/y"}}, "/x"},
		{Profile{ConfigDir: "~/.claude-b"}, filepath.Join(h, ".claude-b")},
		{Profile{Env: []string{"A=1", "CLAUDE_CONFIG_DIR=/y"}}, "/y"},
		{Profile{}, filepath.Join(h, ".claude")},
	}
	for _, c := range cases {
		if got := c.p.ConfigDirPath(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.p, got, c.want)
		}
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "/daemon")
	if got := (Profile{}).ConfigDirPath(); got != "/daemon" {
		t.Errorf("daemon env: %q", got)
	}
}

// Decision 0046, V0.provider-policy: Profile exposes non-secret AuthKind on the
// wire while keeping Auth (secret name, config details) excluded via json:"-".
func TestProfileAuthKindJSON(t *testing.T) {
	t.Parallel()
	for _, kind := range []cli.AuthKind{cli.CLILogin, cli.APIKey, cli.NoAuth} {
		p := Provider{
			ID:   "acme-" + string(kind),
			Name: "Acme",
			Auth: cli.Auth{Kind: kind, Secret: "super-secret-ref"},
		}.Profile(nil, "")
		if p.AuthKind != string(kind) {
			t.Fatalf("AuthKind = %q, want %q", p.AuthKind, kind)
		}
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		raw := string(b)
		if !strings.Contains(raw, `"authKind":"`+string(kind)+`"`) {
			t.Fatalf("missing authKind in JSON: %s", raw)
		}
		if strings.Contains(raw, "super-secret-ref") {
			t.Fatalf("secret leaked in Profile JSON: %s", raw)
		}
	}
}

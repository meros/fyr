package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/secrets"
	"github.com/meros/fyr/internal/store"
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

// Decision 0047, V0.project-groups: provider.update accepts groups alongside
// projects, and DTO and Profile expose Groups on the wire.
func TestProviderGroupsUpdateAndDTO(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "fyr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reg := &Registry{
		DB:      st,
		Secrets: secrets.Files(filepath.Join(dir, "secrets")),
		Home:    dir,
	}
	if err := reg.Load(); err != nil {
		t.Fatal(err)
	}
	if r := reg.Run(api.Cmd{
		CommandID: "c1",
		Action:    "provider.create",
		Args: core.Args{
			"id":     "work-claude",
			"name":   "Work Claude",
			"kind":   "claude-account",
			"groups": []any{"g_acme", " g_acme ", "g_beta"},
		},
	}); !r.OK {
		t.Fatalf("provider.create failed: %+v", r)
	}
	list := reg.List()
	if len(list) != 1 || !slices.Equal(list[0].Groups, []string{"g_acme", "g_beta"}) {
		t.Fatalf("DTO.Groups = %v, want [g_acme g_beta]", list[0].Groups)
	}
	profs := reg.Profiles()
	if len(profs) != 1 || !slices.Equal(profs[0].Groups, []string{"g_acme", "g_beta"}) {
		t.Fatalf("Profile.Groups = %v, want [g_acme g_beta]", profs[0].Groups)
	}

	// provider.update changes groups and clears when given empty list.
	if r := reg.Run(api.Cmd{
		CommandID: "c2",
		Action:    "provider.update",
		Args:      core.Args{"id": "work-claude", "groups": []any{"g_acme"}},
	}); !r.OK {
		t.Fatalf("provider.update failed: %+v", r)
	}
	if got := reg.List()[0].Groups; !slices.Equal(got, []string{"g_acme"}) {
		t.Fatalf("updated DTO.Groups = %v, want [g_acme]", got)
	}
	if r := reg.Run(api.Cmd{
		CommandID: "c3",
		Action:    "provider.update",
		Args:      core.Args{"id": "work-claude", "groups": []any{}},
	}); !r.OK {
		t.Fatalf("provider.update clear failed: %+v", r)
	}
	if got := reg.List()[0].Groups; len(got) != 0 {
		t.Fatalf("cleared DTO.Groups = %v, want empty", got)
	}
}

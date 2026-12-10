package provider

import (
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// V0.adapter-registry (2): a provider whose CLI this Fyr does not know is
// not run as claude; the list says why and offers it to no thread.
func TestUnknownCLIIsNotClaude(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := newReg(t, f)
	r.put(Provider{ID: "acme", Name: "Acme", CLI: "acme", Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "~/.claude"}}, -1)
	if err := r.Load(); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, d := range r.List() {
		if d.ID != "acme" {
			continue
		}
		found = true
		if d.Status == Ready || !strings.Contains(d.Need, `"acme"`) || len(d.Efforts) != 0 || d.CanLogin {
			t.Fatalf("unknown CLI listed as %+v", d)
		}
	}
	if !found {
		t.Fatal("the provider is not listed")
	}
	for _, p := range r.Profiles() {
		if p.ID == "acme" && p.Unavailable == "" {
			t.Fatal("a provider on an unknown CLI is offered")
		}
	}
	if _, err := r.fromArgs(Provider{}, map[string]any{"kind": KindEndpoint, "cli": "acme", "name": "x", "baseURL": "https://example.com"}, true); err == nil {
		t.Fatal("a provider on an unknown CLI was created")
	}
}

// V0.cli-caps: the kinds the web knows come from the adapters, unchanged.
func TestLoginKindsStay(t *testing.T) {
	t.Parallel()
	if got := strings.Join(loginKinds(), ","); got != "claude-account,agy-account,pi-account" {
		t.Fatalf("login kinds %q", got)
	}
	for cliID, want := range map[string]string{"": "claude-account", "claude": "claude-account", "agy": "agy-account", "pi": "pi-account"} {
		if got := (Provider{CLI: cliID, Auth: cli.Auth{Kind: cli.CLILogin}}).Kind(); got != want {
			t.Errorf("Kind(%q) = %q, want %q", cliID, got, want)
		}
	}
	if got := (Provider{CLI: "agy", Auth: cli.Auth{Kind: cli.APIKey}}).Kind(); got != KindEndpoint {
		t.Errorf("an agy key is %q", got)
	}
}

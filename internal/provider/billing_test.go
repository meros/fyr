package provider

import (
	"testing"

	"github.com/meros/fyr/internal/cli"
)

func TestBillingOf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind cli.AuthKind
		base string
		want string
	}{
		{cli.CLILogin, "", "subscription"},
		{cli.CLILogin, "https://llm.example.com", "subscription"},
		{cli.APIKey, "", "api-key"},
		{cli.APIKey, "https://api.anthropic.com", "api-key"},
		{cli.APIKey, "https://llm.example.com/v1", "endpoint"},
		{"", "", "none"},
	} {
		if got := BillingOf(cli.Auth{Kind: c.kind}, cli.Endpoint{BaseURL: c.base}); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.kind, c.base, got, c.want)
		}
	}
}

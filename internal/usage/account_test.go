package usage

import (
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

func TestAccountID(t *testing.T) {
	a := AccountID("/home/acme/.claude")
	if !strings.HasPrefix(a, "a_") || len(a) != 14 {
		t.Fatalf("account id %q", a)
	}
	if strings.Contains(a, "acme") {
		t.Fatalf("the identity leaks: %q", a)
	}
	if AccountID("/home/acme/.claude") != a {
		t.Fatal("one identity is one account")
	}
	if AccountID("key:acme") == a {
		t.Fatal("two identities are two accounts")
	}
}

func TestBillingOf(t *testing.T) {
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

package usage

import (
	"strings"
	"testing"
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

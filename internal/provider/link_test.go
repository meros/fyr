package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

const testLink = "l_0123456789abcdef"

func profileOf(t *testing.T, r *Registry, id string) Profile {
	t.Helper()
	for _, p := range r.Profiles() {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no profile %s", id)
	return Profile{}
}

// Decision 0056: the link is on the record, survives a restart and an update,
// changes nothing else, and goes with "".
func TestProviderLink(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := newReg(t, f)
	seed(t, r, Provider{ID: "claude", Name: "Claude", Auth: cli.Auth{Kind: cli.CLILogin}},
		Provider{ID: "other", Name: "Other", Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "~/.claude-other"}})
	before, _ := r.get("claude")

	if rep := r.Run(cmd("provider.link", map[string]any{"id": "claude", "link": "nope"})); rep.OK || rep.Status != 400 {
		t.Fatalf("a bad link: %+v", rep)
	}
	if rep := r.Run(cmd("provider.link", map[string]any{"id": "gone", "link": testLink})); rep.OK || rep.Status != 404 {
		t.Fatalf("an unknown provider: %+v", rep)
	}
	if rep := r.Run(cmd("provider.link", map[string]any{"id": "claude", "link": testLink})); !rep.OK {
		t.Fatal(rep.Error)
	}
	if rep := r.Run(cmd("provider.link", map[string]any{"id": "other", "link": testLink})); rep.OK || rep.Status != 409 {
		t.Fatalf("two providers of one host in a link: %+v", rep)
	}
	if rep := r.Run(cmd("provider.update", map[string]any{"id": "claude", "name": "Claude"})); !rep.OK {
		t.Fatal(rep.Error)
	}
	if err := r.Load(); err != nil {
		t.Fatal(err)
	}
	if profileOf(t, r, "claude").Link != testLink || r.List()[0].Link != testLink {
		t.Fatalf("the link is not kept: %+v", r.List()[0])
	}
	if rep := r.Run(cmd("provider.link", map[string]any{"id": "claude", "link": ""})); !rep.OK {
		t.Fatal(rep.Error)
	}
	after, _ := r.get("claude")
	x, _ := json.Marshal(before)
	y, _ := json.Marshal(after)
	if string(x) != string(y) {
		t.Fatalf("linked and unlinked:\n%s\nwas:\n%s", y, x)
	}
}

// Two hosts on one account say one loginId, whatever folder holds the login;
// another account or organization says another. The ids and the email do not
// show in it, and a login Fyr cannot name says nothing.
func TestLoginID(t *testing.T) {
	t.Parallel()
	account := func(acct, org string) string {
		return `{"numStartups":3,"oauthAccount":{"accountUuid":"` + acct + `","organizationUuid":"` + org + `","emailAddress":"someone@example.com"}}`
	}
	f, g := newFixture(t), newFixture(t)
	a, b := newReg(t, f), newReg(t, g)
	seed(t, a, Provider{ID: "claude", Name: "Claude", Auth: cli.Auth{Kind: cli.CLILogin}},
		Provider{ID: "token", Name: "Token", Auth: cli.Auth{Kind: cli.CLILogin}, TokenLogin: true},
		Provider{ID: "key", Name: "Key", Auth: cli.Auth{Kind: cli.APIKey}, Endpoint: cli.Endpoint{BaseURL: "https://api.example.com"}})
	seed(t, b, Provider{ID: "work", Name: "Claude", Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "~/.claude-work"}})
	if got := profileOf(t, a, "claude").LoginID; got != "" {
		t.Fatalf("no account file, yet %q", got)
	}
	main := filepath.Join(f.home, ".claude.json")
	write := func(file, body string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(file), 0o700)
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(main, account("acct-1", "org-1"))
	write(filepath.Join(g.home, ".claude-work", ".credentials.json"), `{}`)
	write(filepath.Join(g.home, ".claude-work", ".claude.json"), account("acct-1", "org-1"))
	onA, onB := profileOf(t, a, "claude").LoginID, profileOf(t, b, "work").LoginID
	if onA == "" || onA != onB || a.List()[0].LoginID != onA {
		t.Fatalf("one account: %q on a, %q on b, %q in the list", onA, onB, a.List()[0].LoginID)
	}
	if strings.Contains(onA, "acct") || strings.Contains(onA, "org") || len(onA) != 18 {
		t.Fatalf("loginId %q", onA)
	}
	// The next sign-in on that folder is another account (a longer file, so
	// that a filesystem with coarse times shows the change too).
	write(main, account("acct-1", "org-number-2"))
	if got := profileOf(t, a, "claude").LoginID; got == "" || got == onA {
		t.Fatalf("another organization: %q, was %q", got, onA)
	}
	for _, id := range []string{"token", "key"} {
		if got := profileOf(t, a, id).LoginID; got != "" {
			t.Fatalf("%s says %q", id, got)
		}
	}
	// A stored token wins over the folder's login, which may be another account.
	if rep := a.Run(cmd("provider.setKey", map[string]any{"id": "claude", "key": wrapTok})); !rep.OK {
		t.Fatal(rep.Error)
	}
	if got := profileOf(t, a, "claude").LoginID; got != "" {
		t.Fatalf("a token login says %q", got)
	}
}

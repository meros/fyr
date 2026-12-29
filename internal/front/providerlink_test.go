package front

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// providerOn makes a Claude account on a host and waits until the front's copy
// has it. account is whose login its folder holds; "" is a login the host
// cannot name.
func providerOn(t *testing.T, front string, h *settingsHost, host, name, account string) string {
	t.Helper()
	dir := filepath.Join(h.reg.Home, ".claude-"+name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(`{}`), 0o600)
	signIn(t, h, name, account)
	code, rep := post(t, front+"/api/h/"+host+"/command", fmt.Sprintf(`{"commandId":%q,"action":"provider.create","args":{"name":%q,"kind":"claude-account","configDir":%q}}`, probe(), name, dir))
	if code != 200 || rep["ok"] != true {
		t.Fatalf("provider.create on %s: %d %v", host, code, rep)
	}
	ref := host + "/" + rep["result"].(map[string]any)["id"].(string)
	readProviders(t, front, host)
	eventually(t, "the front has "+ref, func() bool { return copyOfProvider(t, front, ref) != nil })
	return ref
}

// signIn makes account the login of the provider's folder.
func signIn(t *testing.T, h *settingsHost, name, account string) {
	t.Helper()
	if account == "" {
		return
	}
	body := fmt.Sprintf(`{"oauthAccount":{"accountUuid":%q,"organizationUuid":"org"}}`, account)
	if err := os.WriteFile(filepath.Join(h.reg.Home, ".claude-"+name, ".claude.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readProviders makes the front read a host's providers now, as a client's
// read of its state does at most every 10 s.
func readProviders(t *testing.T, front, host string) {
	t.Helper()
	f := testFront(t, front)
	f.mu.Lock()
	var at *link
	for _, l := range f.all() {
		if f.idOfLocked(l) == host {
			at = l
			l.profilesAt = l.profilesAt.Add(-2 * profilesGap)
		}
	}
	f.mu.Unlock()
	f.refreshProfiles(at)
}

func copyOfProvider(t *testing.T, front, ref string) map[string]any {
	t.Helper()
	f := testFront(t, front)
	f.mu.Lock()
	defer f.mu.Unlock()
	tg, _, err := f.providerAtLocked(ref)
	if err != nil {
		return nil
	}
	return tg.p
}

func providerLinkOf(h *settingsHost, ref string) string {
	for _, p := range h.reg.Providers() {
		if strings.HasSuffix(ref, "/"+p.ID) {
			return p.Link
		}
	}
	return "?"
}

func linkProviders(t *testing.T, front string, refs ...string) (int, map[string]any) {
	t.Helper()
	return post(t, front+"/api/front/command", fmt.Sprintf(`{"commandId":%q,"action":"front.providerLink","args":{"refs":["%s"]}}`, probe(), strings.Join(refs, `","`)))
}

func unlinkProvider(t *testing.T, front, ref string) (int, map[string]any) {
	t.Helper()
	return post(t, front+"/api/front/command", fmt.Sprintf(`{"commandId":%q,"action":"front.providerUnlink","args":{"ref":%q}}`, probe(), ref))
}

func twoHosts(t *testing.T) (a, b *settingsHost, url string) {
	t.Helper()
	a, b = newSettingsHostID(t, "a", "TEST-A"), newSettingsHostID(t, "b", "TEST-B")
	f := newFront(t, HostConfig{Name: "a", URL: a.hs.URL}, HostConfig{Name: "b", URL: b.hs.URL})
	online(t, f.URL, 2)
	return a, b, f.URL
}

// Decision 0056: a link is stored on each host's own record, one member per
// host, only while the hosts can be written; unlinking one of two leaves two
// plain providers.
func TestProviderLink(t *testing.T) {
	t.Parallel()
	a, b, url := twoHosts(t)
	onA, onB := providerOn(t, url, a, "TEST-A", "acme", "one"), providerOn(t, url, b, "TEST-B", "work", "one")
	second := providerOn(t, url, a, "TEST-A", "second", "")

	if code, rep := linkProviders(t, url, onA, second); code != 400 {
		t.Fatalf("two of one host: %d %v", code, rep)
	}
	if code, rep := linkProviders(t, url, onA); code != 400 {
		t.Fatalf("one provider: %d %v", code, rep)
	}
	code, rep := linkProviders(t, url, onA, onB)
	if code != 200 || rep["ok"] != true {
		t.Fatalf("link: %d %v", code, rep)
	}
	link := providerLinkOf(a, onA)
	if link == "" || link != providerLinkOf(b, onB) {
		t.Fatalf("links %q and %q", link, providerLinkOf(b, onB))
	}
	// The front's copy, which the clients read, has it with no wait.
	if copyOfProvider(t, url, onA)["link"] != link || copyOfProvider(t, url, onB)["link"] != link {
		t.Fatal("the front's copy has no link")
	}
	if code, rep := linkProviders(t, url, second, onB); code != 409 {
		t.Fatalf("a second member on a host: %d %v", code, rep)
	}
	if code, rep := unlinkProvider(t, url, onB); code != 200 {
		t.Fatalf("unlink: %d %v", code, rep)
	}
	if x, y := providerLinkOf(a, onA), providerLinkOf(b, onB); x != "" || y != "" {
		t.Fatalf("after unlink: a %q, b %q", x, y)
	}
	if p := copyOfProvider(t, url, onA); p["link"] != nil {
		t.Fatalf("the front's copy after unlink: %v", p)
	}

	b.setDown(true)
	eventually(t, "b offline", func() bool { return getState(t, url).Hosts[1]["online"] == false })
	code, rep = linkProviders(t, url, onA, onB)
	if msg, _ := rep["error"].(string); code != 409 || !strings.HasPrefix(msg, "b is offline") {
		t.Fatalf("an offline host: %d %v", code, rep)
	}
	if got := providerLinkOf(a, onA); got != "" {
		t.Fatalf("a refused link was stored on a: %q", got)
	}
}

// Of three members one leaves and two stay linked.
func TestProviderUnlinkOneOfThree(t *testing.T) {
	t.Parallel()
	a, b, c := newSettingsHostID(t, "a", "TEST-A"), newSettingsHostID(t, "b", "TEST-B"), newSettingsHostID(t, "c", "TEST-C")
	f := newFront(t, HostConfig{Name: "a", URL: a.hs.URL}, HostConfig{Name: "b", URL: b.hs.URL}, HostConfig{Name: "c", URL: c.hs.URL})
	online(t, f.URL, 3)
	onA, onB, onC := providerOn(t, f.URL, a, "TEST-A", "acme", "one"), providerOn(t, f.URL, b, "TEST-B", "acme", ""), providerOn(t, f.URL, c, "TEST-C", "acme", "two")
	if code, rep := linkProviders(t, f.URL, onA, onB); code != 200 {
		t.Fatalf("link: %d %v", code, rep)
	}
	// c is another account than a, a member the command does not name.
	if code, rep := linkProviders(t, f.URL, onB, onC); code != 409 {
		t.Fatalf("another account than a member's: %d %v", code, rep)
	}
	// Nor does b, which cannot say its account, hide that a and c differ.
	if code, rep := linkProviders(t, f.URL, onB, onA, onC); code != 409 {
		t.Fatalf("two accounts beside an unknown one: %d %v", code, rep)
	}
	signIn(t, c, "acme", "one")
	readProviders(t, f.URL, "TEST-C")
	eventually(t, "c's new login", func() bool {
		return copyOfProvider(t, f.URL, onC)["loginId"] == copyOfProvider(t, f.URL, onA)["loginId"]
	})
	if code, rep := linkProviders(t, f.URL, onB, onC); code != 200 {
		t.Fatalf("the third: %d %v", code, rep)
	}
	link := providerLinkOf(a, onA)
	if code, rep := unlinkProvider(t, f.URL, onB); code != 200 {
		t.Fatalf("unlink: %d %v", code, rep)
	}
	if x, y, z := providerLinkOf(a, onA), providerLinkOf(b, onB), providerLinkOf(c, onC); x != link || y != "" || z != link {
		t.Fatalf("after unlink: a %q, b %q, c %q", x, y, z)
	}
}

// Two logins that both name their account and differ are refused; one that
// cannot name it is the owner's to link. Two kinds of provider never link.
func TestProviderLinkOtherAccount(t *testing.T) {
	t.Parallel()
	a, b, url := twoHosts(t)
	onA := providerOn(t, url, a, "TEST-A", "acme", "one")
	other, unnamed := providerOn(t, url, b, "TEST-B", "other", "two"), providerOn(t, url, b, "TEST-B", "unnamed", "")
	code, rep := linkProviders(t, url, onA, other)
	if msg, _ := rep["error"].(string); code != 409 || msg != "acme on a and other on b are signed in to different accounts" {
		t.Fatalf("another account: %d %v", code, rep)
	}
	code, rep = post(t, url+"/api/h/TEST-B/command", `{"commandId":"key","action":"provider.create","args":{"name":"Router","kind":"endpoint","baseURL":"https://api.example.com"}}`)
	if code != 200 {
		t.Fatalf("endpoint: %d %v", code, rep)
	}
	key := "TEST-B/" + rep["result"].(map[string]any)["id"].(string)
	readProviders(t, url, "TEST-B")
	eventually(t, "the front has the endpoint", func() bool { return copyOfProvider(t, url, key) != nil })
	if code, rep := linkProviders(t, url, onA, key); code != 409 {
		t.Fatalf("a login and a key: %d %v", code, rep)
	}
	if code, rep := linkProviders(t, url, onA, unnamed); code != 200 {
		t.Fatalf("by hand: %d %v", code, rep)
	}
	// A member that signs in to another account later keeps its link.
	link := providerLinkOf(b, unnamed)
	signIn(t, b, "unnamed", "two")
	readProviders(t, url, "TEST-B")
	eventually(t, "the new login", func() bool { return copyOfProvider(t, url, unnamed)["loginId"] != nil })
	if got := providerLinkOf(b, unnamed); got != link || copyOfProvider(t, url, unnamed)["link"] != link {
		t.Fatalf("unlinked by itself: %q, was %q", got, link)
	}
}

// A host that cannot store the link is named with why; the others keep it, and
// linking again finishes it.
func TestProviderLinkPartly(t *testing.T) {
	t.Parallel()
	a, b, url := twoHosts(t)
	onA, onB := providerOn(t, url, a, "TEST-A", "acme", "one"), providerOn(t, url, b, "TEST-B", "acme", "one")
	b.refuse.Store(&hostRefusal{action: "provider.link", code: 400, err: "unknown action provider.link"})
	code, rep := linkProviders(t, url, onA, onB)
	if code != 200 {
		t.Fatalf("link: %d %v", code, rep)
	}
	res := rep["result"].(map[string]any)
	failed, _ := res["failed"].([]any)
	if fmt.Sprint(res["stored"]) != "[TEST-A]" || len(failed) != 1 || failed[0].(map[string]any)["host"] != "TEST-B" {
		t.Fatalf("stored %v, failed %v", res["stored"], failed)
	}
	if msg := failed[0].(map[string]any)["error"]; msg != "b needs an update of Fyr to link providers" {
		t.Fatalf("words: %q", msg)
	}
	link := providerLinkOf(a, onA)
	if link == "" || providerLinkOf(b, onB) != "" {
		t.Fatalf("a %q, b %q", link, providerLinkOf(b, onB))
	}
	b.refuse.Store(nil)
	if code, rep := linkProviders(t, url, onA, onB); code != 200 || providerLinkOf(b, onB) != link {
		t.Fatalf("again: %d %v, b %q", code, rep, providerLinkOf(b, onB))
	}
	// No host stored it: an error, not a link.
	a.refuse.Store(&hostRefusal{action: "provider.link", code: 400, err: "disk full"})
	if code, _ := unlinkProvider(t, url, onA); code != 502 || providerLinkOf(a, onA) != link || providerLinkOf(b, onB) != link {
		t.Fatalf("a failed unlink: %d, a %q, b %q", code, providerLinkOf(a, onA), providerLinkOf(b, onB))
	}
}

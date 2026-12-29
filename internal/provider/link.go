package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/hostfs"
)

// Decision 0056: linked providers. Every host keeps its own provider record;
// a link id on the records says they are one account. The quota identity
// (identity) cannot say it: it names a login's folder on this host, which is
// the same path on two hosts with two accounts.

// link stores or clears a provider's link. The rest of the record, its login,
// its key and its threads do not change.
func (r *Registry) link(id, link string) api.Reply {
	if link != "" && !core.ValidLink(link) {
		return api.Reply{Error: "link must be l_ and 16 to 32 hex digits"}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	at := -1
	for i, x := range r.list {
		if x.ID == id {
			at = i
		} else if link != "" && x.Link == link {
			return api.Reply{Error: x.Name + " on this host is in this link already: one provider per host", Status: 409}
		}
	}
	if at < 0 {
		return api.Reply{Error: "no provider " + id, Status: 404}
	}
	p := r.list[at]
	p.Link = link
	if err := r.put(p, at); err != nil {
		return fail(err)
	}
	r.list[at] = p
	return api.Reply{Result: map[string]string{"id": id, "link": link}}
}

// accountRead is a CLI's account file as it was last parsed.
type accountRead struct {
	mod     time.Time
	size    int64
	account string
}

// loginID tells whether two logins are one account: a one-way hash of the
// random ids the CLI notes for its login. "" when nothing says it: another
// CLI, a key, or a token (the folder's login may be another account's). Asked
// of a provider that is ready. It goes to the owner's fronts and clients only,
// never into a log.
func (r *Registry) loginID(p Provider) string {
	if p.Auth.Kind != cli.CLILogin || p.TokenLogin {
		return ""
	}
	ad, err := adapterFor(p.CLI)
	if err != nil {
		return ""
	}
	ar, ok := ad.(cli.AccountReader)
	if !ok {
		return ""
	}
	if _, err := r.key(p); err == nil {
		return "" // its sessions log in with the stored token
	}
	auth := p.Auth
	if auth.ConfigDir != "" {
		auth.ConfigDir = hostfs.ExpandHome(auth.ConfigDir, r.Home)
	}
	account := r.accountIn(ar, ar.AccountFile(auth, r.Home))
	if account == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("fyr login " + p.CLI + " " + account))
	return "u_" + hex.EncodeToString(sum[:8])
}

// accountIn reads the account in a CLI's file, again only when the file
// changed: it can be megabytes, and every state read asks.
func (r *Registry) accountIn(ar cli.AccountReader, file string) string {
	st, err := os.Stat(file)
	if err != nil {
		return ""
	}
	r.amu.Lock()
	defer r.amu.Unlock()
	if c, ok := r.accounts[file]; ok && c.mod.Equal(st.ModTime()) && c.size == st.Size() {
		return c.account
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	if r.accounts == nil {
		r.accounts = map[string]accountRead{}
	}
	c := accountRead{mod: st.ModTime(), size: st.Size(), account: ar.ParseAccount(b)}
	r.accounts[file] = c
	return c.account
}

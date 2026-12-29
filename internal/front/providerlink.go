package front

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/stream"
)

// Decision 0056: linked providers, in the shape of linked projects (0034).
// Every host keeps its own provider record, and a link id on the records says
// they are one account. front.providerLink and front.providerUnlink name
// records by ref (<hostId>/<id>); each host stores its own. No login, key or
// token is read or sent: only the link id is.

const (
	KindProviderLink   = "front.providerLink"
	KindProviderUnlink = "front.providerUnlink"
)

// providerTarget is one provider record a link command writes.
type providerTarget struct {
	l    *link
	host string // install id
	id   string // the host's own provider id
	p    map[string]any
}

func (t providerTarget) str(k string) string { s, _ := t.p[k].(string); return s }

// providerAtLocked is the provider a ref names, in this front's copy; the
// caller holds f.mu. The error is for the owner, the int its status.
func (f *Front) providerAtLocked(ref string) (providerTarget, int, error) {
	host, id, ok := strings.Cut(ref, "/")
	if !ok || host == "" || id == "" {
		return providerTarget{}, 400, fmt.Errorf("%q is not a provider ref (<host id>/<provider id>)", ref)
	}
	for _, l := range f.all() {
		if f.idOfLocked(l) != host {
			continue
		}
		if !l.online {
			return providerTarget{}, 409, fmt.Errorf("%s is offline: a link is stored on the host itself, so link it when the host is back", l.name())
		}
		for _, p := range providersOf(l) {
			if p["id"] == id {
				return providerTarget{l: l, host: host, id: id, p: p}, 200, nil
			}
		}
		return providerTarget{}, 404, fmt.Errorf("%s has no provider %s", l.name(), id)
	}
	return providerTarget{}, 404, fmt.Errorf("this front follows no host %s", host)
}

// providersOf is a host's providers as the front last read them.
func providersOf(l *link) []map[string]any {
	ps, _ := l.env["profiles"].([]any)
	out := make([]map[string]any, 0, len(ps))
	for _, x := range ps {
		if p, ok := x.(map[string]any); ok {
			out = append(out, p)
		}
	}
	return out
}

// oneAccount is why two records cannot be one account, or nil. Two hosts that
// both say whose login they hold must agree; a host that cannot say it leaves
// it to the owner.
func oneAccount(a, b providerTarget) error {
	cliOf := func(t providerTarget) string {
		if c := t.str("cli"); c != "" {
			return c
		}
		return "claude"
	}
	name := func(t providerTarget) string { return t.str("name") + " on " + t.l.name() }
	if cliOf(a) != cliOf(b) || a.str("authKind") != b.str("authKind") {
		return fmt.Errorf("%s and %s are different kinds of provider, so they are not one account", name(a), name(b))
	}
	if x, y := a.str("loginId"), b.str("loginId"); x != "" && y != "" && x != y {
		return fmt.Errorf("%s and %s are signed in to different accounts", name(a), name(b))
	}
	return nil
}

// writeProviderLink stores link on one record, on its host and then in this
// front's copy.
func (f *Front) writeProviderLink(ctx context.Context, t providerTarget, actor principal.Principal, origin, link, commandID string) error {
	if _, err := f.hostCommand(ctx, t.l, actor, origin, hostkinds.KindProviderLink, commandID, map[string]any{"id": t.id, "link": link}); err != nil {
		return err
	}
	f.noteProviderLink(t.l, t.id, link)
	return nil
}

// noteProviderLink puts the link a host just stored into this front's copy of
// its providers and sends the clients the list: a host's stream carries no
// providers, and the front reads them again only now and then.
func (f *Front) noteProviderLink(l *link, id, link string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	was, _ := l.env["profiles"].([]any)
	ps := slices.Clone(was)
	for i, x := range ps {
		p, _ := x.(map[string]any)
		if p["id"] != id {
			continue
		}
		cp := maps.Clone(p)
		if link == "" {
			delete(cp, "link")
		} else {
			cp["link"] = link
		}
		ps[i] = cp
	}
	if sameJSON(was, ps) {
		return
	}
	l.env["profiles"] = ps
	l.profilesSeq++ // a read that started before this is older
	l.dirty = true
	if b, err := json.Marshal(map[string]any{"profiles": ps}); err == nil {
		f.publishFrameLocked(l, stream.FrameProfiles, b)
	}
	f.publishHostsLocked() // a host's row carries them too
}

// linkTargetsLocked checks what front.providerLink {refs} names and gives its
// records and the link they have already ("" for none). The caller holds f.mu.
func (f *Front) linkTargetsLocked(refs []any) ([]providerTarget, string, int, error) {
	var targets []providerTarget
	named, link := map[string]string{}, ""
	for _, x := range refs {
		ref, _ := x.(string)
		t, code, err := f.providerAtLocked(ref)
		if err != nil {
			return nil, "", code, err
		}
		if _, dup := named[t.host]; dup {
			return nil, "", 400, fmt.Errorf("%s is named twice: a linked provider is one login per host", t.l.name())
		}
		for _, o := range targets { // each pair: a host that cannot say its account hides nothing between two that can
			if err := oneAccount(o, t); err != nil {
				return nil, "", 409, err
			}
		}
		if has := t.str("link"); has != "" {
			if link != "" && has != link {
				return nil, "", 409, fmt.Errorf("these providers belong to two different links: unlink one first")
			}
			link = has
		}
		named[t.host] = t.id
		targets = append(targets, t)
	}
	if link == "" {
		return targets, "", 200, nil
	}
	// A member the command does not name: it may sit on a named host, and it
	// has to be the same account too.
	for _, l := range f.all() {
		host := f.idOfLocked(l)
		for _, p := range providersOf(l) {
			if p["link"] != link || p["id"] == named[host] {
				continue
			}
			if _, on := named[host]; on {
				return nil, "", 409, fmt.Errorf("%s already has a provider in this link: a linked provider is one login per host", l.name())
			}
			member := providerTarget{l: l, host: host, p: p}
			for _, t := range targets {
				if t.str("link") == link {
					continue // joined before: a later sign-in is the owner's to sort out
				}
				if err := oneAccount(member, t); err != nil {
					return nil, "", 409, err
				}
			}
		}
	}
	return targets, link, 200, nil
}

// providerLinkCommand runs front.providerLink {refs}: the records become
// members of one link, the one a record already has or a new one. Every host
// named must be online; at most one member per host; two links never merge.
// A link on some members only is a valid state: the reply names the hosts
// that stored it and those that did not.
func (f *Front) providerLinkCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	actor, origin := f.principalOf(r), originOf(r)
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		refs, _ := args["refs"].([]any)
		if len(refs) < 2 || len(refs) > maxLinkRefs {
			return 400, api.Reply{Error: fmt.Sprintf("refs must name 2 to %d providers", maxLinkRefs), Status: 400}
		}
		f.mu.Lock()
		targets, link, code, err := f.linkTargetsLocked(refs)
		f.mu.Unlock()
		if err != nil {
			return refusal(code, err)
		}
		if link == "" {
			link = newLinkID()
		}
		stored, failed := []string{}, []linkFail{}
		var last error
		// Every named host is written, also one this front already shows with
		// the link: its copy of the record can be behind the host.
		for _, t := range targets {
			if err := f.writeProviderLink(context.Background(), t, actor, origin, link, commandID+":"+t.host); err != nil {
				f.opt.Logf("front: provider link on %s: %v", t.l.name(), err)
				failed, last = append(failed, linkFail{t.host, err.Error()}), err
				continue
			}
			stored = append(stored, t.host)
		}
		if len(stored) == 0 {
			return refusal(502, last)
		}
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"link": link, "stored": stored, "failed": failed}}
	})
}

// providerUnlinkCommand runs front.providerUnlink {ref}: that record leaves
// its link and keeps everything else. When one member is left, it leaves too:
// a link of one says nothing, and both are then plain providers again. A last
// member whose host cannot be written keeps its link, which shows as none.
func (f *Front) providerUnlinkCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	actor, origin := f.principalOf(r), originOf(r)
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		ref, _ := args["ref"].(string)
		f.mu.Lock()
		t, code, err := f.providerAtLocked(ref)
		var rest []providerTarget
		if link := t.str("link"); err == nil && link != "" {
			for _, l := range f.all() {
				for _, p := range providersOf(l) {
					if m := (providerTarget{l: l, host: f.idOfLocked(l), p: p}); p["link"] == link && m.host != t.host {
						m.id = m.str("id")
						rest = append(rest, m)
					}
				}
			}
		}
		f.mu.Unlock()
		if err != nil {
			return refusal(code, err)
		}
		if err := f.writeProviderLink(context.Background(), t, actor, origin, "", commandID+":"+t.host); err != nil {
			return refusal(502, err)
		}
		if len(rest) == 1 {
			if err := f.writeProviderLink(context.Background(), rest[0], actor, origin, "", commandID+":"+rest[0].host); err != nil {
				f.opt.Logf("front: the last provider of a link on %s: %v", rest[0].l.name(), err)
			}
		}
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"ref": ref}}
	})
}

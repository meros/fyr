package front

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/principal"
)

// Decision 0034: linked projects. Every host keeps its own project record; a
// link id on the records makes them one project to the owner. A link spans
// hosts, so the front writes it: front.projectLink and front.projectUnlink
// name records by ref (<hostId>/<id>), and each host stores its own record's
// link. A link on some members only is a valid state: the reply names the
// hosts that stored it and the hosts that did not.

const (
	KindProjectLink   = "front.projectLink"
	KindProjectUnlink = "front.projectUnlink"
	KindProjectShared = "front.projectShared"
	KindProjectAdd    = "front.projectAdd"
	maxLinkRefs       = 16
	maxLinkSync       = 1000
)

type syncSlot struct {
	key string
	gen uint64
}

// markLinkSyncLocked records key in the bounded FIFO link-sync deduplication
// ring and returns its generation; the caller holds f.mu.
func (f *Front) markLinkSyncLocked(key string) uint64 {
	if f.linkSync == nil {
		f.linkSync = map[string]uint64{}
	}
	f.linkSyncGen++
	gen := f.linkSyncGen
	if len(f.linkSyncOrder) < maxLinkSync {
		f.linkSyncOrder = append(f.linkSyncOrder, syncSlot{key: key, gen: gen})
	} else {
		old := f.linkSyncOrder[f.linkSyncHead]
		if f.linkSync[old.key] == old.gen {
			delete(f.linkSync, old.key)
		}
		f.linkSyncOrder[f.linkSyncHead] = syncSlot{key: key, gen: gen}
		f.linkSyncHead = (f.linkSyncHead + 1) % maxLinkSync
	}
	f.linkSync[key] = gen
	return gen
}

func (f *Front) unmarkLinkSync(key string, gen uint64) {
	f.mu.Lock()
	if f.linkSync[key] == gen {
		delete(f.linkSync, key)
	}
	f.mu.Unlock()
}

// linkTarget is one project record a link command writes.
type linkTarget struct {
	l      *link
	host   string // install id
	id     string // the host's own project id
	linked string // its link now
}

// linkFail is why a host did not store a link.
type linkFail struct {
	Host  string `json:"host"`
	Error string `json:"error"`
}

// projectAtLocked is the project a ref names; the caller holds f.mu. The
// error is for the owner, the int its status.
func (f *Front) projectAtLocked(ref string) (linkTarget, int, error) {
	host, id, ok := strings.Cut(ref, "/")
	if !ok || host == "" || id == "" {
		return linkTarget{}, 400, fmt.Errorf("%q is not a project ref (<host id>/<project id>)", ref)
	}
	for _, l := range f.all() {
		if f.idOfLocked(l) != host {
			continue
		}
		if !l.online {
			return linkTarget{}, 409, fmt.Errorf("%s is offline: a link is stored on the host itself, so link it when the host is back", l.name())
		}
		for _, p := range l.projects {
			if p["id"] == id {
				linked, _ := p["link"].(string)
				return linkTarget{l: l, host: host, id: id, linked: linked}, 200, nil
			}
		}
		return linkTarget{}, 404, fmt.Errorf("%s has no project %s", l.name(), id)
	}
	return linkTarget{}, 404, fmt.Errorf("this front follows no host %s", host)
}

// hostCommand runs one project command on a host.
func (f *Front) hostCommand(ctx context.Context, l *link, actor principal.Principal, origin, action, commandID string, args map[string]any) (map[string]any, error) {
	body, _ := json.Marshal(map[string]any{"commandId": commandID, "action": action, "args": args})
	ctx, cancel := context.WithTimeout(ctx, hostCallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", l.base.String()+"/api/command", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.doHost(l, req, actor, origin)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r struct {
		Error  string         `json:"error"`
		Result map[string]any `json:"result"`
	}
	decErr := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&r)
	if resp.StatusCode == 200 {
		if decErr != nil {
			return nil, fmt.Errorf("%s: the answer was not understood: %w", l.name(), decErr)
		}
		return r.Result, nil
	}
	if strings.HasPrefix(r.Error, "unknown action") {
		return nil, fmt.Errorf("%s needs an update of Fyr to link projects", l.name())
	}
	if r.Error == "" {
		r.Error = resp.Status
	}
	return nil, fmt.Errorf("%s: %s", l.name(), r.Error)
}

// writeLink stores link on one record.
func (f *Front) writeLink(ctx context.Context, t linkTarget, actor principal.Principal, origin, link, commandID string) error {
	_, err := f.hostCommand(ctx, t.l, actor, origin, core.KindProjectLink, commandID, map[string]any{"id": t.id, "link": link})
	return err
}

func refusal(code int, err error) (int, api.Reply) {
	return code, api.Reply{Error: err.Error(), Status: code}
}

// projectLinkCommand runs front.projectLink {refs}: the records become
// members of one link, the one a record already has or a new one. Every host
// named must be online; at most one member per host; two links never merge.
func (f *Front) projectLinkCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	actor, origin := f.principalOf(r), originOf(r)
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		raw, _ := args["refs"].([]any)
		if len(raw) < 2 || len(raw) > maxLinkRefs {
			return 400, api.Reply{Error: fmt.Sprintf("refs must name 2 to %d projects", maxLinkRefs), Status: 400}
		}
		f.mu.Lock()
		var targets []linkTarget
		hosts, link := map[string]string{}, ""
		for _, x := range raw {
			ref, _ := x.(string)
			t, code, err := f.projectAtLocked(ref)
			if err != nil {
				f.mu.Unlock()
				return refusal(code, err)
			}
			if _, dup := hosts[t.host]; dup {
				f.mu.Unlock()
				return 400, api.Reply{Error: t.l.name() + " is named twice: a linked project has one folder per host", Status: 400}
			}
			if t.linked != "" && link != "" && t.linked != link {
				f.mu.Unlock()
				return 409, api.Reply{Error: "these projects belong to two different links: unlink one first", Status: 409}
			}
			if t.linked != "" {
				link = t.linked
			}
			hosts[t.host] = t.id
			targets = append(targets, t)
		}
		// A member the command does not name may sit on a named host.
		for _, l := range f.all() {
			host := f.idOfLocked(l)
			want, named := hosts[host]
			for _, p := range l.projects {
				if named && link != "" && p["link"] == link && p["id"] != want {
					f.mu.Unlock()
					return 409, api.Reply{Error: l.name() + " already has a project in this link: a linked project has one folder per host", Status: 409}
				}
			}
		}
		fresh := link == ""
		first := map[string]any{}
		for _, p := range targets[0].l.projects {
			if p["id"] == targets[0].id {
				first = p
			}
		}
		shared := sharedOf(first)
		f.mu.Unlock()
		if fresh {
			link = newLinkID()
		}
		stored, failed := []string{}, []linkFail{}
		var last error
		// Every named host is written, also one this front already shows with
		// the link: its copy of the record is a frame behind the host, so the
		// host may not have it (V0.link-writes-through-a-stale-copy). The
		// write is the same reduce for a record that has the link already.
		for _, t := range targets {
			if err := f.writeLink(context.Background(), t, actor, origin, link, commandID+":"+t.host); err != nil {
				f.opt.Logf("front: project link on %s: %v", t.l.name(), err)
				failed, last = append(failed, linkFail{t.host, err.Error()}), err
				continue
			}
			f.noteLink(t.l, t.id, link)
			stored = append(stored, t.host)
		}
		if len(stored) == 0 {
			return refusal(502, last)
		}
		// A new link takes the first project's values; a member joining an
		// older link gets the link's newest from the catch-up.
		if fresh {
			at := time.Now().UTC()
			for _, t := range targets {
				if slices.Contains(stored, t.host) {
					if err := f.writeShared(context.Background(), t.l, actor, origin, t.id, link, shared, at, commandID+":shared:"+t.host); err != nil {
						f.opt.Logf("front: shared values on %s: %v", t.l.name(), err)
						continue
					}
					f.noteShared(t.l, t.id, shared, at)
				}
			}
		} else {
			f.mu.Lock()
			f.syncLinksLocked()
			f.mu.Unlock()
		}
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"link": link, "stored": stored, "failed": failed}}
	})
}

// projectUnlinkCommand runs front.projectUnlink {ref}: that record leaves its
// link and keeps its values and its threads.
func (f *Front) projectUnlinkCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	actor, origin := f.principalOf(r), originOf(r)
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		ref, _ := args["ref"].(string)
		f.mu.Lock()
		t, code, err := f.projectAtLocked(ref)
		f.mu.Unlock()
		if err != nil {
			return refusal(code, err)
		}
		// Written even when this front shows the record without a link: its
		// copy is a frame behind the host (V0.link-writes-through-a-stale-copy).
		if err := f.writeLink(context.Background(), t, actor, origin, "", commandID+":"+t.host); err != nil {
			return refusal(502, err)
		}
		f.noteLink(t.l, t.id, "")
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"ref": ref}}
	})
}

// linksLocked is every link's members; the caller holds f.mu.
func (f *Front) linksLocked() map[string][]linkMember {
	out := map[string][]linkMember{}
	for _, l := range f.all() {
		for _, p := range l.projects {
			link, _ := p["link"].(string)
			id, _ := p["id"].(string)
			if link != "" && id != "" {
				out[link] = append(out[link], linkMember{l, id, sharedAtOf(p), p})
			}
		}
	}
	return out
}

// writeShared stores the shared values on one record.
func (f *Front) writeShared(ctx context.Context, l *link, actor principal.Principal, origin, id, link string, vals map[string]any, at time.Time, commandID string) error {
	args := map[string]any{"id": id, "link": link, "at": at.UTC().Format(time.RFC3339Nano)}
	for k, v := range vals {
		args[k] = v
	}
	_, err := f.hostCommand(ctx, l, actor, origin, core.KindProjectShared, commandID, args)
	return err
}

// noteShared puts what a host just stored into this front's copy of its
// project, without waiting for the host's event: an edit that follows at once
// starts from the newest values, not from the older ones the event has yet to
// replace (it would write the old ones back). The event, when it comes, is
// the same record.
func (f *Front) noteShared(l *link, id string, vals map[string]any, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, p := range l.projects {
		if pid, _ := p["id"].(string); pid != id {
			continue
		}
		if sharedAtOf(p).After(at) {
			return // a newer record is already here
		}
		cp := make(map[string]any, len(p)+1)
		for k, v := range p {
			cp[k] = v
		}
		for k, v := range vals {
			cp[k] = v
		}
		cp["sharedAt"] = at.UTC().Format(time.RFC3339Nano)
		l.projects[i] = cp
		return
	}
}

// noteLink puts the link a host just stored into this front's copy of its
// project, as noteShared does for the values (V0.shared-edit-after-link): a
// shared edit that follows at once reaches the member this front just linked,
// instead of skipping it until the host's next frame carries the link. The
// event, when it comes, is the same record.
func (f *Front) noteLink(l *link, id, link string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, p := range l.projects {
		if pid, _ := p["id"].(string); pid != id {
			continue
		}
		if p["link"] == link || (link == "" && p["link"] == nil) {
			return
		}
		cp := make(map[string]any, len(p)+1)
		for k, v := range p {
			cp[k] = v
		}
		if link == "" {
			delete(cp, "link")
		} else {
			cp["link"] = link
		}
		l.projects[i] = cp
		return
	}
}

// noteMember puts a record a host just made, with its link and shared
// values, into this front's copy of that host's projects (V0.project-add-notes).
// When the host's frame already brought it, only the link and the values are
// noted. The host's event, when it comes, is the same record.
func (f *Front) noteMember(l *link, id, link, folder string, vals map[string]any, at time.Time) {
	f.mu.Lock()
	known := false
	for _, p := range l.projects {
		if pid, _ := p["id"].(string); pid == id {
			known = true
		}
	}
	if !known {
		p := map[string]any{"id": id}
		if folder != "" {
			p["folder"] = folder
		}
		l.projects = append([]map[string]any{f.stampProject(l, p)}, l.projects...)
	}
	f.mu.Unlock()
	f.noteLink(l, id, link)
	f.noteShared(l, id, vals, at)
}

// syncLinksLocked sends a link's newest shared values to each online member
// that keeps older ones (it was offline, or it just joined). The stamp is in
// the command id, so fronts doing this at once change nothing twice. The
// caller holds f.mu.
func (f *Front) syncLinksLocked() {
	for link, ms := range f.linksLocked() {
		best := newestMember(ms)
		if best.at.IsZero() {
			continue
		}
		for _, m := range ms {
			key := link + ":" + best.at.UTC().Format(time.RFC3339Nano) + ":" + m.id
			if !m.l.online || !best.at.After(m.at) || f.linkSync[key] != 0 {
				continue
			}
			gen := f.markLinkSyncLocked(key)
			member, vals, at, lk := m, sharedOf(best.p), best.at, link
			f.goSync(func(ctx context.Context) {
				if err := f.writeShared(ctx, member.l, principal.Principal{}, "", member.id, lk, vals, at, "shared:"+key); err != nil {
					f.opt.Logf("front: shared values to %s: %v", member.l.name(), err)
					f.unmarkLinkSync(key, gen) // the next frame tries again
				}
			})
		}
	}
	f.syncImagesLocked()
	f.syncPlaybooksLocked()
	f.syncGroupsLocked()
}

// writeSharedGroup stores groupId and own on one linked member stamped by GroupAt.
func (f *Front) writeSharedGroup(ctx context.Context, l *link, actor principal.Principal, origin, id, link, groupID string, own map[string]any, at time.Time, commandID string) error {
	args := map[string]any{"id": id, "link": link, "at": at.UTC().Format(time.RFC3339Nano), "groupId": groupID}
	if len(own) > 0 {
		args["own"] = own
	}
	_, err := f.hostCommand(ctx, l, actor, origin, core.KindProjectSharedGroup, commandID, args)
	return err
}

// noteSharedGroup updates this front's cached project copy with the just-written
// groupId, own, and groupAt so immediate follow-up edits see the newest stamp.
func (f *Front) noteSharedGroup(l *link, id, groupID string, own map[string]any, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, p := range l.projects {
		if pid, _ := p["id"].(string); pid != id {
			continue
		}
		if groupAtOf(p).After(at) {
			return
		}
		cp := make(map[string]any, len(p)+2)
		for k, v := range p {
			cp[k] = v
		}
		if groupID == "" {
			delete(cp, "groupId")
			delete(cp, "own")
		} else {
			cp["groupId"] = groupID
			if len(own) > 0 {
				cp["own"] = own
			} else {
				delete(cp, "own")
			}
		}
		cp["groupAt"] = at.UTC().Format(time.RFC3339Nano)
		l.projects[i] = cp
		return
	}
}

// syncGroupsLocked propagates the newest groupId and own overrides (stamped by
// GroupAt) across online members of each link via project.sharedGroup (decision
// 0047 §3). Never piggybacked on SharedAt so older hosts during rolling upgrades
// cannot clobber group membership. The caller holds f.mu.
func (f *Front) syncGroupsLocked() {
	mergedGroups := f.mergedGroupsLocked(time.Now())
	for link, ms := range f.linksLocked() {
		best := ms[0]
		for _, m := range ms[1:] {
			if groupAtOf(m.p).After(groupAtOf(best.p)) {
				best = m
			}
		}
		at := groupAtOf(best.p)
		if at.IsZero() {
			continue
		}
		bestGroupID, _ := best.p["groupId"].(string)
		bestOwn := ownOf(best.p)
		for _, m := range ms {
			key := "group:" + link + ":" + at.UTC().Format(time.RFC3339Nano) + ":" + m.id
			if !m.l.online || !at.After(groupAtOf(m.p)) || f.linkSync[key] != 0 {
				continue
			}
			// If m is still in a group that has been deleted, let catchUpGroupsLocked
			// deliver the tombstone via host.projectGroupsSet so the host atomically
			// materializes both the project and Provider.Groups without racing.
			if curGID, _ := m.p["groupId"].(string); curGID != "" && bestGroupID == "" {
				if g, ok := mergedGroups[curGID]; ok && g.DeletedAt != nil {
					continue
				}
			}
			gen := f.markLinkSyncLocked(key)
			member, gid, own, lk, stamp := m, bestGroupID, bestOwn, link, at
			f.goSync(func(ctx context.Context) {
				if err := f.writeSharedGroup(ctx, member.l, principal.Principal{}, "", member.id, lk, gid, own, stamp, key); err != nil {
					f.opt.Logf("front: project group to %s: %v", member.l.name(), err)
					if !strings.Contains(err.Error(), "needs an update of Fyr") {
						f.unmarkLinkSync(key, gen) // the next frame tries again
					}
				}
			})
		}
	}
}

// syncPlaybooksLocked gives each online member of a link the playbook that
// was written last (V0.project-playbook): what an agent learned or the owner
// corrected on one host is known on the others. The playbook has its own
// stamp, playbookAt, as the image has; the member whose stamp is newest is
// the source, and its record as this front last saw it is what is sent, so
// its host need not be online. The caller holds f.mu.
func (f *Front) syncPlaybooksLocked() {
	for link, ms := range f.linksLocked() {
		best := ms[0]
		for _, m := range ms[1:] {
			if playbookAtOf(m.p).After(playbookAtOf(best.p)) {
				best = m
			}
		}
		at := playbookAtOf(best.p)
		if at.IsZero() {
			continue
		}
		for _, m := range ms {
			key := "playbook:" + link + ":" + at.UTC().Format(time.RFC3339Nano) + ":" + m.id
			if !m.l.online || !at.After(playbookAtOf(m.p)) || f.linkSync[key] != 0 {
				continue
			}
			gen := f.markLinkSyncLocked(key)
			member, playbook, lk, stamp := m, best.p["playbook"], link, at
			f.goSync(func(ctx context.Context) {
				args := map[string]any{"id": member.id, "link": lk, "at": stamp.UTC().Format(time.RFC3339Nano), "playbook": playbook}
				if _, err := f.hostCommand(ctx, member.l, principal.Principal{}, "", core.KindProjectSharedPlaybook, key, args); err != nil {
					f.opt.Logf("front: playbook to %s: %v", member.l.name(), err)
					f.unmarkLinkSync(key, gen) // the next frame tries again
				}
			})
		}
	}
}

// syncImagesLocked gives each online member of a link the image that was set
// last (V0.linked-values-sync): the member whose imageAt is newest is the
// source, and an online member with an older imageAt gets its picture (read
// from the source's host, so that host must be online) or its removal, with
// the source's imageAt. The image has its own stamp, so a name edit copies no
// picture. The caller holds f.mu.
func (f *Front) syncImagesLocked() {
	for link, ms := range f.linksLocked() {
		best := ms[0]
		for _, m := range ms[1:] {
			if imageAtOf(m.p).After(imageAtOf(best.p)) {
				best = m
			}
		}
		at := imageAtOf(best.p)
		if at.IsZero() {
			continue
		}
		image, _ := best.p["image"].(string)
		by := ""
		if b, ok := best.p["by"].(map[string]any); ok {
			by, _ = b["image"].(string)
		}
		for _, m := range ms {
			key := "image:" + link + ":" + at.UTC().Format(time.RFC3339Nano) + ":" + m.id
			if !m.l.online || !at.After(imageAtOf(m.p)) || f.linkSync[key] != 0 || (image != "" && !best.l.online) {
				continue
			}
			gen := f.markLinkSyncLocked(key)
			member, src, lk, img, imgBy, stamp := m, best, link, image, by, at
			f.goSync(func(ctx context.Context) {
				err := f.copyImage(ctx, src, member, lk, img, imgBy, stamp, key)
				if err != nil {
					f.opt.Logf("front: project image to %s: %v", member.l.name(), err)
					f.unmarkLinkSync(key, gen) // the next frame tries again
				}
			})
		}
	}
}

// copyImage stores src's image (or its removal, image "") on m's record.
func (f *Front) copyImage(ctx context.Context, src, m linkMember, link, image, by string, at time.Time, commandID string) error {
	args := map[string]any{"id": m.id, "link": link, "at": at.UTC().Format(time.RFC3339Nano), "image": image, "by": by}
	if image != "" {
		png, err := f.iconOf(ctx, src)
		if err != nil {
			return err
		}
		args["png"] = base64.StdEncoding.EncodeToString(png)
	}
	_, err := f.hostCommand(ctx, m.l, principal.Principal{}, "", core.KindProjectSharedImage, commandID, args)
	return err
}

// iconOf reads a member's stored icon, the larger square.
func (f *Front) iconOf(ctx context.Context, m linkMember) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, hostCallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", m.l.base.String()+"/api/projects/"+url.PathEscape(m.id)+"/icon?size=128", nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.doHost(m.l, req, principal.Principal{}, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: icon: %s", m.l.name(), resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

// projectSharedCommand runs front.projectShared {link, name?, color?, icon?,
// quiet?, quietNow?, quietLift?, priority?, agentSettle?}: the link's newest values with these changed, stamped later than
// anything this front has seen and written to every online member. An offline
// member catches up when it is back.
func (f *Front) projectSharedCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	actor, origin := f.principalOf(r), originOf(r)
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		if err := checkShared(args); err != nil {
			return refusal(400, err)
		}
		link, _ := args["link"].(string)
		f.mu.Lock()
		ms := f.linksLocked()[link]
		if len(ms) == 0 {
			f.mu.Unlock()
			return 404, api.Reply{Error: "no project has the link " + link, Status: 404}
		}
		best := newestMember(ms)
		vals := sharedOf(best.p)
		bestGroup := ms[0]
		for _, m := range ms[1:] {
			if groupAtOf(m.p).After(groupAtOf(bestGroup.p)) {
				bestGroup = m
			}
		}
		bestGroupID, _ := bestGroup.p["groupId"].(string)
		bestGroupAt := groupAtOf(bestGroup.p)
		bestOwn := ownOf(bestGroup.p)
		f.mu.Unlock()
		for _, k := range sharedKeys {
			if v, ok := args[k]; ok {
				vals[k] = v
			}
		}
		// Decision 0047: if the linked project is grouped and the owner explicitly
		// edited an inheritable field via front.projectShared, mark own.<field>=true
		// via project.sharedGroup stamped by GroupAt (separate from SharedAt).
		needOwnSync := false
		if bestGroupID != "" {
			for _, k := range groupInheritableKeys {
				if _, edited := args[k]; edited {
					if bestOwn[k] != true {
						bestOwn[k] = true
						needOwnSync = true
					}
				}
			}
		}
		at := time.Now().UTC()
		if !at.After(best.at) {
			at = best.at.Add(time.Millisecond)
		}
		groupAt := at
		if !groupAt.After(bestGroupAt) {
			groupAt = bestGroupAt.Add(time.Millisecond)
		}
		stored, failed := []string{}, []linkFail{}
		var last error
		// ownFails are the members that stored the values but not the own mark.
		ownFails, ownStored := []linkFail{}, 0
		for _, m := range ms {
			f.mu.Lock()
			host, on := f.idOfLocked(m.l), m.l.online
			f.mu.Unlock()
			if !on {
				continue // it catches up
			}
			if err := f.writeShared(context.Background(), m.l, actor, origin, m.id, link, vals, at, commandID+":"+host); err != nil {
				failed, last = append(failed, linkFail{host, err.Error()}), err
				continue
			}
			f.noteShared(m.l, m.id, vals, at)
			if needOwnSync {
				if err := f.writeSharedGroup(context.Background(), m.l, actor, origin, m.id, link, bestGroupID, bestOwn, groupAt, commandID+":group:"+host); err != nil {
					f.opt.Logf("front: project group override on %s: %v", m.l.name(), err)
					msg := err.Error()
					if n := m.l.name(); !strings.HasPrefix(msg, n+":") && !strings.HasPrefix(msg, n+" ") {
						msg = n + ": " + msg // the client shows the text alone
					}
					ownFails = append(ownFails, linkFail{host, msg})
				} else {
					f.noteSharedGroup(m.l, m.id, bestGroupID, bestOwn, groupAt)
					ownStored++
				}
			}
			stored = append(stored, host)
		}
		if len(stored) == 0 {
			if last == nil {
				last = fmt.Errorf("every host of this project is offline")
			}
			return refusal(502, last)
		}
		// A missed own mark is the owner's to see only when nothing heals it:
		// every member that stored the values missed it (no member holds the
		// newer groupAt for syncGroupsLocked to copy), or the host is too old
		// for project.sharedGroup and never takes it. One member that has the
		// mark is enough: syncGroupsLocked copies it to the others and retries.
		for _, e := range ownFails {
			if ownStored == 0 || strings.Contains(e.Error, "needs an update of Fyr") {
				failed = append(failed, e)
			}
		}
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"link": link, "stored": stored, "failed": failed}}
	})
}

// projectAddCommand runs front.projectAdd {ref, host, folder}: the project
// the ref names gets a member on that host, made there with its folder. A
// project not yet linked gets a link now.
func (f *Front) projectAddCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	actor, origin := f.principalOf(r), originOf(r)
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		ref, _ := args["ref"].(string)
		host, _ := args["host"].(string)
		folder, _ := args["folder"].(string)
		ctx := context.Background()
		f.mu.Lock()
		from, code, err := f.projectAtLocked(ref)
		if err != nil {
			f.mu.Unlock()
			return refusal(code, err)
		}
		var to *link
		for _, l := range f.all() {
			if f.idOfLocked(l) == host {
				to = l
			}
		}
		switch {
		case to == nil:
			f.mu.Unlock()
			return 404, api.Reply{Error: "this front follows no host " + host, Status: 404}
		case !to.online:
			name := to.name()
			f.mu.Unlock()
			return 409, api.Reply{Error: name + " is offline", Status: 409}
		case to == from.l:
			f.mu.Unlock()
			return 400, api.Reply{Error: "the project is already on " + to.name(), Status: 400}
		}
		var first map[string]any
		for _, p := range from.l.projects {
			if p["id"] == from.id {
				first = p
			}
		}
		link, vals, at := from.linked, sharedOf(first), time.Now().UTC()
		groupID, _ := first["groupId"].(string)
		groupOwn, groupAt := ownOf(first), groupAtOf(first)
		if ms := f.linksLocked()[link]; link != "" {
			for _, m := range ms {
				if m.l == to {
					name := to.name()
					f.mu.Unlock()
					return 409, api.Reply{Error: name + " already has this project", Status: 409}
				}
			}
			if best := newestMember(ms); !best.at.IsZero() {
				vals, at = sharedOf(best.p), best.at
			}
			for _, m := range ms {
				if ga := groupAtOf(m.p); ga.After(groupAt) {
					groupID, _ = m.p["groupId"].(string)
					groupOwn, groupAt = ownOf(m.p), ga
				}
			}
		}
		f.mu.Unlock()
		fresh := link == ""
		if fresh {
			link = newLinkID()
			if err := f.writeLink(ctx, from, actor, origin, link, commandID+":from"); err != nil {
				return refusal(502, err)
			}
			f.noteLink(from.l, from.id, link)
			if err := f.writeShared(ctx, from.l, actor, origin, from.id, link, vals, at, commandID+":from-shared"); err != nil {
				return refusal(502, err)
			}
			f.noteShared(from.l, from.id, vals, at)
		}
		create := map[string]any{"name": vals["name"], "link": link}
		if folder != "" {
			create["folder"] = folder
		}
		made, err := f.hostCommand(ctx, to, actor, origin, core.KindProjectCreate, commandID+":create", create)
		if err != nil {
			return refusal(502, err)
		}
		id, _ := made["id"].(string)
		t := linkTarget{l: to, host: host, id: id}
		// A host too old for links ignores link in project.create; this refuses there.
		if err := f.writeLink(ctx, t, actor, origin, link, commandID+":link"); err != nil {
			return refusal(502, err)
		}
		if err := f.writeShared(ctx, to, actor, origin, id, link, vals, at, commandID+":shared"); err != nil {
			return refusal(502, err)
		}
		// V0.project-add-notes: the front's copy holds the link on both
		// members once the add is answered, so a second add right after
		// finds b already a member (409) instead of making a new link.
		f.noteMember(to, id, link, folder, vals, at)
		if !groupAt.IsZero() {
			if err := f.writeSharedGroup(ctx, to, actor, origin, id, link, groupID, groupOwn, groupAt, commandID+":group"); err != nil {
				f.opt.Logf("front: project group on %s: %v", to.name(), err)
			} else {
				f.noteSharedGroup(to, id, groupID, groupOwn, groupAt)
			}
		}
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"link": link, "id": host + "/" + id}}
	})
}

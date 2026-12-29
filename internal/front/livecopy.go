package front

// V0.front-live-copy: a front answers a client's read of another host's state
// from the copy it keeps in step with that host, instead of passing the read on
// over the link between the two. The copy changes and is sent on under one lock,
// and a client subscribes before it reads, so nothing falls between the two.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/stream"
)

// profilesGap is the least time between two reads of a host's providers after
// clients read its state. A provider can change with no sign on the stream (a
// login made outside Fyr), and its host is the only one to know.
const profilesGap = 10 * time.Second

// liveCopy reports whether the front's copy answers r, a read of l's state. Only
// a host behind a peer link: the one in this process answers as fast itself. And
// only for a device whose read that host has answered: who may read a host is the
// host's to say, and it may not know a new device yet (V0.live-copy-device). Not
// while a write that was answered through this front is still on its way in the
// stream: who wrote and then reads finds it (V0.live-copy-own-write).
func (f *Front) liveCopy(l *link, r *http.Request) bool {
	if l.lt == nil || !l.lt.hasPeer() || l.lt.wrote.Load() > l.lt.heard.Load() {
		return false
	}
	q := r.URL.Query()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !l.online || !l.takes[f.principalOf(r).ID] {
		return false
	}
	if !q.Has("ids") || q.Get("index") == "1" {
		return len(l.unread) == 0
	}
	for _, id := range strings.Split(q.Get("ids"), ",") {
		if l.raw[id] == nil || l.unread[id] {
			return false // the host may have it, or a newer one
		}
	}
	return true
}

// noteTaken keeps what l's host says of the device it answered: a read of its
// state it gave, or a call it refused because of who asked.
func (f *Front) noteTaken(l *link, resp *http.Response) {
	p, ok := principal.From(resp.Request.Context())
	if !ok || p.ID == "" {
		return
	}
	refused := resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden && resp.Request.Method == http.MethodGet
	took := resp.StatusCode == http.StatusOK && resp.Request.Method == http.MethodGet && strings.HasSuffix(resp.Request.URL.Path, "/api/state")
	if !refused && !took {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if refused {
		delete(l.takes, p.ID)
		return
	}
	if l.takes == nil {
		l.takes = map[string]bool{}
	}
	l.takes[p.ID] = true
}

// refreshProfiles reads l's providers beside an answer from the copy, and sends
// the clients those that changed.
func (f *Front) refreshProfiles(l *link) {
	f.mu.Lock()
	due := l.online && l.ctx != nil && time.Since(l.profilesAt) >= profilesGap
	ctx, seq := l.ctx, l.profilesSeq
	if due {
		l.profilesAt = time.Now()
	}
	f.mu.Unlock()
	if !due {
		return
	}
	f.goSync(func(context.Context) {
		var ps []any
		if err := f.get(ctx, l, "/api/profiles", &ps); err != nil {
			return // the copy stays; the next read tries again
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if l.profilesSeq != seq {
			l.profilesAt = time.Time{} // changed meanwhile: this answer may be from before it
			return
		}
		if sameJSON(l.env["profiles"], ps) {
			return
		}
		l.env["profiles"] = ps
		l.dirty = true
		if b, err := json.Marshal(map[string]any{"profiles": ps}); err == nil {
			f.publishFrameLocked(l, stream.FrameProfiles, b)
		}
		f.publishHostsLocked() // a host's row carries them too
	})
}

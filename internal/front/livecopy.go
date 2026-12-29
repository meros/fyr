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

	"github.com/meros/fyr/internal/stream"
)

// profilesGap is the least time between two reads of a host's providers after
// clients read its state. A provider can change with no sign on the stream (a
// login made outside Fyr), and its host is the only one to know.
const profilesGap = 10 * time.Second

// liveCopy reports whether the front's copy answers r, a read of l's state. Only
// a host behind a peer link: the one in this process answers as fast itself.
func (f *Front) liveCopy(l *link, r *http.Request) bool {
	if l.lt == nil || !l.lt.hasPeer() {
		return false
	}
	q := r.URL.Query()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !l.online {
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

// refreshProfiles reads l's providers beside an answer from the copy, and sends
// the clients those that changed.
func (f *Front) refreshProfiles(l *link) {
	f.mu.Lock()
	due := l.online && l.ctx != nil && time.Since(l.profilesAt) >= profilesGap
	ctx := l.ctx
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

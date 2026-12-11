package desktop

import (
	"sync"

	"github.com/meros/fyr/internal/core"
)

// Notification is what the shell posts on org.freedesktop.Notifications.
type Notification struct {
	Key      string // replacement key (thread ref, or "summary:<title>")
	Summary  string
	Body     string
	Ref      string // the thread a click opens ("" opens the inbox)
	Urgency  byte   // 0 low, 1 normal, 2 critical
	Replaces uint32 // the id of this thread/summary's notification on screen, 0 for none
}

// Notifications maps the feed to the desktop's notifications: one per
// thread (or per summary title), so a newer notice replaces its older one
// (as Web Push's topic and tag do, V0.notification-polish), and a click maps
// back to the thread.
type Notifications struct {
	mu    sync.Mutex
	byKey map[string]uint32
	keyOf map[uint32]string
	refOf map[uint32]string
	shown map[uint32]string // the state each notification was posted for
}

// Plan is the notification for n.
func (ns *Notifications) Plan(n Notice) Notification {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	// Critical would pass Do Not Disturb, which quiet hours are for, so
	// everything is normal; a finished thread or away summary is low.
	urg := byte(1)
	if n.State == "done" || n.State == "summary" {
		urg = 0
	}
	title := n.Title
	if title == "" {
		title = "Fyr"
	}
	key := n.Ref
	if key == "" && n.State == "summary" {
		key = "summary:" + title
	}
	return Notification{Key: key, Summary: title, Body: n.Body, Ref: n.Ref, Urgency: urg, Replaces: ns.byKey[key]}
}

// Posted records the id the server gave the notification for ref, shown
// for state.
func (ns *Notifications) Posted(ref, state string, id uint32) {
	ns.PostedKey(ref, ref, state, id)
}

// PostedKey records the id the server gave the notification tracked under
// key (thread ref or summary key), clicking to ref, shown for state.
func (ns *Notifications) PostedKey(key, ref, state string, id uint32) {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if ns.byKey == nil {
		ns.byKey, ns.keyOf, ns.refOf, ns.shown = map[string]uint32{}, map[uint32]string{}, map[uint32]string{}, map[uint32]string{}
	}
	if key != "" {
		if old, ok := ns.byKey[key]; ok && old != id {
			delete(ns.keyOf, old)
			delete(ns.refOf, old)
			delete(ns.shown, old)
		}
		ns.byKey[key] = id
		ns.keyOf[id] = key
	}
	ns.shown[id] = state
	ns.refOf[id] = ref
}

// Clicked is the thread of notification id, and whether it is one of ours.
func (ns *Notifications) Clicked(id uint32) (string, bool) {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	ref, ok := ns.refOf[id]
	return ref, ok
}

// Closed forgets notification id.
func (ns *Notifications) Closed(id uint32) {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if key, ok := ns.keyOf[id]; ok {
		delete(ns.keyOf, id)
		if ns.byKey[key] == id {
			delete(ns.byKey, key)
		}
	}
	delete(ns.refOf, id)
	delete(ns.shown, id)
}

// Stale is the notifications to close now that thread threadID is in
// state: those shown for another state (web/src/push.ts
// notificationIsStale, which the page applies to the service worker's).
// When threadID == "" and state == "summary", returns all open summary
// notifications so opening Fyr clears them.
func (ns *Notifications) Stale(threadID, state string) []uint32 {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	var out []uint32
	if threadID == "" && state == "summary" {
		for id, st := range ns.shown {
			if st == "summary" {
				out = append(out, id)
			}
		}
		return out
	}
	for id, ref := range ns.refOf {
		if ref == "" || !RefHasThread(ref, threadID) {
			continue
		}
		stale := ns.shown[id] != state
		if ns.shown[id] == "quota" {
			stale = state == string(core.Working) || state == string(core.Settled) || state == string(core.Archived)
		}
		if stale {
			out = append(out, id)
		}
	}
	return out
}

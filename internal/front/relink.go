package front

// V0.front-relink: a link that broke and was made again within the front's
// tries never shows as offline, so no client reads the host's state again (the
// client does that when a host's reachability changes). What the host changed in
// between is only in the snapshot the front just took: the front sends it on.

import (
	"bytes"
	"encoding/json"
	"reflect"

	"github.com/meros/fyr/internal/stream"
)

// maxRelinkThreads is the most threads a relink sends as frames. A client's
// queue holds 512 frames (stream.Hub) and the live ones go through it too; past
// this the clients read again, each only the threads that differ (V0.state-index).
const maxRelinkThreads = 200

// held is what the front had of a host before a new snapshot replaced it.
type held struct {
	raw      map[string]*threadDoc
	projects []map[string]any
	env      map[string]any
}

// relinkFrames are the parts of a host's state that have a frame, and the key
// their value has in it ("" is the value itself).
var relinkFrames = []struct{ env, event, key string }{
	{"goals", stream.FrameGoals, "goals"},
	{"stacks", stream.FrameStacks, "stacks"},
	{"liveSlots", stream.FrameLiveSlots, "liveSlots"},
	{"trains", stream.FrameTrains, "trains"},
	{"groupProviders", stream.FrameGroupProviders, "groupProviders"},
	{stream.FrameDeploy, stream.FrameDeploy, ""},
	{"stall", stream.FrameStall, ""},
	{"profiles", stream.FrameProfiles, "profiles"},
}

// relinkRead are the parts no frame carries: a change of one makes the clients
// read again. The rest of the state goes out with the front's own frames (hosts,
// hostMarks, projectGroups).
var relinkRead = []string{"actions", "capabilities"}

// relinkedLocked sends the clients what differs between was and what the front
// holds of l now; more threads are still to be read. It reports false when it
// made the clients read again instead. The caller holds f.mu.
func (f *Front) relinkedLocked(l *link, was held, more int) bool {
	if f.sendMissedLocked(l, was, more) {
		return true
	}
	f.hub.DropAll() // each client opens its stream again and reads what differs
	return false
}

// sendMissedLocked reports false, with nothing sent, when frames cannot say it.
func (f *Front) sendMissedLocked(l *link, was held, more int) bool {
	for id := range was.raw {
		if l.raw[id] == nil { // no frame says that a thread is gone
			return false
		}
	}
	for _, k := range relinkRead {
		if !sameJSON(was.env[k], l.env[k]) {
			return false
		}
	}
	var moved []*threadDoc
	for id, d := range l.raw {
		if old := was.raw[id]; old == nil || old.rev != d.rev || old.state != d.state {
			moved = append(moved, d)
		}
	}
	if len(moved)+more > maxRelinkThreads {
		return false
	}
	// Projects first: a new thread may name a new one.
	old := make(map[any]map[string]any, len(was.projects))
	for _, p := range was.projects {
		old[p["id"]] = p
	}
	for _, p := range l.projects {
		o := old[p["id"]]
		delete(old, p["id"])
		if o == nil || revOf(o) != revOf(p) || !sameJSON(o, p) {
			f.sendLocked(l, stream.FrameProject, p)
		}
	}
	for id := range old {
		f.sendLocked(l, stream.FrameProject, map[string]any{"id": id, "deleted": true})
	}
	for _, d := range moved {
		f.sendThreadLocked(l, d)
	}
	for _, x := range relinkFrames {
		v := l.env[x.env]
		if sameJSON(was.env[x.env], v) {
			continue
		}
		if x.key == "" {
			if v != nil { // a state without one leaves the client's; it ages out there
				f.sendLocked(l, x.event, v)
			}
			continue
		}
		if v == nil {
			v = []any{}
			if x.env == "groupProviders" {
				v = map[string]any{}
			}
		}
		f.sendLocked(l, x.event, map[string]any{x.key: v})
	}
	if !sameJSON(was.env["hostMarks"], l.env["hostMarks"]) || !sameJSON(was.env["agentMark"], l.env["agentMark"]) {
		f.publishMarksLocked()
	}
	return true
}

// sendLocked sends v as a frame of host l.
func (f *Front) sendLocked(l *link, event string, v any) {
	if b, err := json.Marshal(v); err == nil {
		f.publishFrameLocked(l, event, b)
	}
}

func sameJSON(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

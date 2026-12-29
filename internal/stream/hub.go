// Package stream is the live side of the host protocol: a hub that fans frames out to subscribers, and the SSE stream that
// writes a subscription with threads as JSON Merge Patches. The host and the
// front both serve it.
package stream

import (
	"encoding/json"
	"sync"
)

// The frames a host sends besides the hello (docs/API-v0.md).
const (
	FrameThread  = "thread"
	FrameProject = "project"
	FrameDeploy  = "deploy"
	// FrameStall is a stall the watchdog saw.
	FrameStall = "stall"
	// FrameHostOrder is the owner's host order, as a host keeps it.
	FrameHostOrder = "hostOrder"
	// FrameHostMarks are the owner's host marks, as a host keeps them.
	FrameHostMarks = "hostMarks"
	// FrameProjectGroups are the replicated project groups (decision 0047).
	FrameProjectGroups = "projectGroups"
	// FrameGroupProviders are this host's host-local group provider policies (decision 0047).
	FrameGroupProviders = "groupProviders"
	// FrameAgentMark is this host's own agent's mark.
	FrameAgentMark = "agentMark"
	// FrameUpdate is this host's update state.
	FrameUpdate = "update"
	// FrameQuotaReset reports that a provider's quota window reset passed for a
	// thread, so the front can push if it still waits.
	FrameQuotaReset = "quotaReset"
	// FrameTrains are the host's merge trains.
	FrameTrains = "trains"
	// FrameGoals are the host's goals, the whole list.
	FrameGoals = "goals"
	// FrameStacks are the host's stacks, the whole list (decision 0054).
	FrameStacks = "stacks"
	// FrameLiveSlots are the host's active stack live slots, the whole list (decision 0054).
	FrameLiveSlots = "liveSlots"
	// FrameFreeze is the owner's freeze of all work on the host.
	FrameFreeze = "freeze"
	FrameEvent  = "event"
	// FrameProfiles are a host's providers, the whole list; a front sends it.
	FrameProfiles = "profiles"
)

// Frame is one Server-Sent Event.
type Frame struct {
	Event string
	Data  []byte
	// Thread is a thread frame's decoded form, shared by the streams; Serve
	// makes one when a frame has none.
	Thread *Thread
}

// Hub fans out frames to stream subscribers. A subscriber that falls 512
// frames behind is dropped; its client reconnects and reloads the snapshot.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Frame]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[chan Frame]struct{}{}} }

func (h *Hub) Subscribe() chan Frame {
	ch := make(chan Frame, 512)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) Unsubscribe(ch chan Frame) {
	h.mu.Lock()
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
	h.mu.Unlock()
}

// DropAll closes every subscription: each client reconnects and reads a
// new hello (a client-only deploy's reload).
func (h *Hub) DropAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		delete(h.subs, ch)
		close(ch)
	}
}

// Send encodes v and publishes it as one frame.
func (h *Hub) Send(event string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.Publish(event, b)
}

// Publish sends an encoded frame (a front relays its hosts' frames).
func (h *Hub) Publish(event string, b []byte) {
	var t *Thread
	if event == FrameThread {
		t = newThread(b, nil)
	}
	h.publish(Frame{event, b, t})
}

// PublishThread sends a thread frame whose decoded form the caller has:
// streams use m instead of decoding b. Neither may change after.
func (h *Hub) PublishThread(b []byte, m map[string]any) {
	h.publish(Frame{FrameThread, b, newThread(b, m)})
}

func (h *Hub) publish(f Frame) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- f:
		default:
			delete(h.subs, ch)
			close(ch)
		}
	}
}

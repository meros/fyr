package stream

import (
	"bytes"
	"encoding/json"
	"sync"
	"sync/atomic"
)

// Thread is a thread frame decoded once and shared by every subscriber
// (V0.fyrd-idle-cpu). Each stream used to decode the same frame twice and diff
// it on its own, so the cost grew with the open browsers and peer links; now
// one decode and, for streams that had the same previous frame, one patch
// serve them all. Neither the map nor what it holds is changed after it is
// made: streams keep it as the base of the next patch.
type Thread struct {
	data []byte
	seq  uint64 // names it in a later frame's patches without keeping it
	once sync.Once
	m    map[string]any // nil when data is not a JSON object
	id   string
	host string

	mu      sync.Mutex
	patches map[uint64][]byte // the patch frame against a previous frame, by its seq
}

var threadSeq atomic.Uint64

// newThread wraps an encoded thread; m, when given, is data decoded (a caller
// that already has it saves the decode).
func newThread(data []byte, m map[string]any) *Thread {
	t := &Thread{data: data, seq: threadSeq.Add(1)}
	if m != nil {
		t.once.Do(func() { t.set(m) })
	}
	return t
}

func (t *Thread) set(m map[string]any) {
	t.m = m
	t.id, _ = m["id"].(string)
	// A front's stream names the host on each frame (decision 0031 2.4): the
	// same thread id on two hosts is two threads.
	t.host, _ = m["host"].(string)
}

func (t *Thread) decoded() map[string]any {
	t.once.Do(func() {
		var m map[string]any
		dec := json.NewDecoder(bytes.NewReader(t.data))
		dec.UseNumber() // revs are nanosecond counts above 2^53
		if dec.Decode(&m) == nil && m != nil {
			t.set(m)
		}
	})
	return t.m
}

// key is the stream's name for the thread: host and id.
func (t *Thread) key() string {
	t.decoded()
	return t.host + "/" + t.id
}

// evict reports whether the thread is deleted or archived, so per-connection
// stream maps can drop it after sending the frame.
func (t *Thread) evict() bool {
	m := t.decoded()
	if m == nil {
		return false
	}
	if del, _ := m["deleted"].(bool); del {
		return true
	}
	if v, ok := m["archivedAt"]; ok && v != nil && v != "" {
		return true
	}
	if att, _ := m["attention"].(map[string]any); att != nil && att["state"] == "archived" {
		return true
	}
	return false
}

// patchFrom is the thread.patch frame that turns prev into t, or nil when the
// whole thread is no larger. Made once per prev for all streams.
func (t *Thread) patchFrom(prev *Thread) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if out, ok := t.patches[prev.seq]; ok {
		return out
	}
	m, pm := t.decoded(), prev.decoded()
	frame := map[string]any{"id": t.id, "rev": m["rev"], "base": pm["rev"], "patch": MergePatchDiff(pm, m)}
	if t.host != "" {
		frame["host"] = t.host
	}
	out, err := json.Marshal(frame)
	if err != nil || len(out) >= len(t.data) {
		out = nil
	}
	if t.patches == nil {
		t.patches = map[uint64][]byte{}
	}
	t.patches[prev.seq] = out
	return out
}

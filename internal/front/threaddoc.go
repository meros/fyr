package front

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"

	"github.com/meros/fyr/internal/core"
)

// threadDoc is a host's thread DTO as the front keeps it:
// the JSON the host sent, plus the two fields the front reads on every frame.
// Kept as bytes, a host's 1600 threads take about the size of their JSON; as
// decoded maps they took three times that, and writing the cache re-encoded
// all of them. One thread is decoded only when a push compares or sends it.
type threadDoc struct {
	b     json.RawMessage
	rev   int64
	state string // attention.state, for the cached index
	needs bool   // attention.section is "needs": in Your move

	sum    [sha256.Size]byte // of b, once hashed (hash)
	hashed bool
}

// hash is the sum of the thread's bytes, taken once: b never changes. Under
// f.mu, or before the front runs.
func (d *threadDoc) hash() [sha256.Size]byte {
	if !d.hashed {
		d.sum, d.hashed = sha256.Sum256(d.b), true
	}
	return d.sum
}

// newThreadDoc reads the header of a thread's JSON; nil when it has no id.
func newThreadDoc(b []byte) (string, *threadDoc) {
	var h struct {
		ID        string          `json:"id"`
		Rev       json.RawMessage `json:"rev"`
		Attention struct {
			State   string `json:"state"`
			Section string `json:"section"`
		} `json:"attention"`
	}
	if json.Unmarshal(b, &h) != nil || h.ID == "" {
		return "", nil
	}
	// A rev the front cannot read is 0, as revOf reads it; the thread stays.
	rev, _ := json.Number(bytes.Trim(h.Rev, `"`)).Int64()
	return h.ID, &threadDoc{b: b, rev: rev, state: h.Attention.State, needs: h.Attention.Section == string(core.NeedsYou)}
}

// threadDocOf keeps a decoded thread (a test's, or one taken from a frame).
// It reads the header from m, not by decoding what it encoded.
func threadDocOf(m map[string]any) (string, *threadDoc) {
	id, _ := m["id"].(string)
	if id == "" {
		return "", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", nil
	}
	return id, &threadDoc{b: b, rev: revOf(m), state: attentionOf(m), needs: sectionOf(m) == string(core.NeedsYou)}
}

// sectionOf is a decoded thread's section, "" when it has none.
func sectionOf(m map[string]any) string {
	a, _ := m["attention"].(map[string]any)
	s, _ := a["section"].(string)
	return s
}

// m decodes the thread; nil for a nil doc.
func (d *threadDoc) m() map[string]any {
	if d == nil {
		return nil
	}
	m, _ := decode(d.b)
	return m
}

// decodeState reads a host's /api/state: its threads stay JSON (decoded per
// thread only when a test hands load maps), the rest decodes as before.
func decodeState(r io.Reader) (map[string]any, error) {
	var top map[string]json.RawMessage
	if err := json.NewDecoder(r).Decode(&top); err != nil {
		return nil, err
	}
	st := make(map[string]any, len(top))
	for k, v := range top {
		if k == "threads" {
			var ts []json.RawMessage
			if err := json.Unmarshal(v, &ts); err != nil {
				return nil, err
			}
			st[k] = ts
			continue
		}
		var x any
		dec := json.NewDecoder(bytes.NewReader(v))
		dec.UseNumber() // revs are nanosecond counts above 2^53
		if err := dec.Decode(&x); err != nil {
			return nil, err
		}
		st[k] = x
	}
	return st, nil
}

// threadDocs reads the threads of a decoded state: JSON from decodeState, or
// maps from a test.
func threadDocs(st map[string]any) map[string]*threadDoc {
	out := map[string]*threadDoc{}
	add := func(id string, d *threadDoc) {
		if d != nil {
			out[id] = d
		}
	}
	switch ts := st["threads"].(type) {
	case []json.RawMessage:
		for _, b := range ts {
			add(newThreadDoc(b))
		}
	case []any:
		for _, x := range ts {
			if m, ok := x.(map[string]any); ok {
				add(threadDocOf(m))
			}
		}
	}
	return out
}

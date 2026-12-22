package front

import "sync"

// maxLinkSync bounds the keys a syncRing remembers.
const maxLinkSync = 1000

// syncRing remembers the shared values of linked projects already sent to a
// member (decision 0034), so a frame that comes before the host stored them
// does not send them again. It is bounded by a FIFO ring, so recent entries
// are not wiped at once. Its lock is a leaf: it is taken with or without
// Front.mu held, and nothing is locked under it.
type syncRing struct {
	mu    sync.Mutex
	gens  map[string]uint64 // key: its generation, while it is remembered
	order []syncSlot
	head  int
	gen   uint64
}

type syncSlot struct {
	key string
	gen uint64
}

// claim records key and returns its generation; ok is false, and nothing
// changes, when key is remembered already.
func (r *syncRing) claim(key string) (gen uint64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gens[key] != 0 {
		return 0, false
	}
	if r.gens == nil {
		r.gens = map[string]uint64{}
	}
	r.gen++
	gen = r.gen
	if len(r.order) < maxLinkSync {
		r.order = append(r.order, syncSlot{key: key, gen: gen})
	} else {
		old := r.order[r.head]
		if r.gens[old.key] == old.gen {
			delete(r.gens, old.key)
		}
		r.order[r.head] = syncSlot{key: key, gen: gen}
		r.head = (r.head + 1) % maxLinkSync
	}
	r.gens[key] = gen
	return gen, true
}

// release forgets key if gen still names it, so the next frame tries again.
func (r *syncRing) release(key string, gen uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gens[key] == gen {
		delete(r.gens, key)
	}
}

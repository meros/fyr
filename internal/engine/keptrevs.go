package engine

// V0.revs-across-restart: a thread that a restart of the host did not change
// keeps its rev. A rev says "this version of the thread's DTO"; clients and
// fronts read a thread again when it moves. Load gives every thread a new one,
// so each update made every phone and front read every thread of the host. A stop
// stores each thread's rev and the hash of its DTO, and the next Load puts the
// rev back on a thread whose DTO still hashes the same. What the restart did to a
// thread, and a new build that shows it otherwise, change the hash.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"

	"github.com/meros/fyr/internal/api"
)

const keptRevsKey = "engine.keptRevs"

type keptRev struct {
	Rev int64  `json:"r"`
	Sum string `json:"s"`
}

// dtoSumsLocked calls f with the hash of each thread's DTO, without its rev and
// its token total. Call
// it with e.mu held.
func dtoSumsLocked(e *Engine, f func(id, sum string)) {
	now := e.Now()
	sum := func(id string, d api.Thread) {
		d.Rev = 0
		d.Usage = nil // the meter sets it after Load, from its ledger: the same total as at the stop
		b, err := json.Marshal(d)
		if err != nil {
			return
		}
		h := sha256.Sum256(b)
		f(id, hex.EncodeToString(h[:12]))
	}
	for id, t := range e.threads {
		sum(id, e.build(t, now))
	}
	for id, row := range e.cold {
		sum(id, e.coldDTO(id, row, now))
	}
}

// saveRevs stores the threads' revs when the host stops: one write.
func saveRevs(e *Engine) {
	kept := map[string]keptRev{}
	e.mu.Lock()
	dtoSumsLocked(e, func(id, sum string) { kept[id] = keptRev{e.revs[id], sum} })
	e.mu.Unlock()
	if len(kept) == 0 {
		return
	}
	b, err := json.Marshal(kept)
	if err == nil {
		err = e.st.SetKV(keptRevsKey, string(b))
	}
	if err != nil {
		log.Printf("the threads' revs were not stored; clients read every thread again: %v", err)
	}
}

// restoreRevs gives the threads their revs back. The stored ones are used once: a
// host that then dies without a stop must not find revs older than what clients
// have. It runs at the end of Load, before a client can connect.
func restoreRevs(e *Engine) {
	s, err := e.st.GetKV(keptRevsKey)
	if err != nil || s == "" {
		return
	}
	if err := e.st.SetKV(keptRevsKey, ""); err != nil {
		log.Printf("the threads' revs were not taken: %v", err)
		return
	}
	var kept map[string]keptRev
	if err := json.Unmarshal([]byte(s), &kept); err != nil {
		log.Printf("the threads' revs could not be read: %v", err)
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	dtoSumsLocked(e, func(id, sum string) {
		if k := kept[id]; k.Rev > 0 && k.Sum == sum {
			e.revs[id] = k.Rev
			e.lastRev = max(e.lastRev, k.Rev) // a clock that went back still gives higher ones
		}
	})
}

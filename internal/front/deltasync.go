package front

// V0.front-delta-sync: a front reads of a host what differs from what it holds.
// The host lists its threads (id, rev, state: V0.state-index); the threads that
// are open come first, and with them the host is online; the settled ones, nearly
// all of a host's, follow beside the live stream. Each batch is kept as it
// arrives, so a link that breaks in the middle goes on from there.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
)

const (
	// deltaBatch threads are read in one answer (about 100 kB compressed), and
	// deltaReads answers at once: a long round trip then does not leave the link
	// idle, and a slow link still ends each answer well within hostReadTimeout.
	deltaBatch = 50
	deltaReads = 4
)

// snapshot is a host's state as just read.
type snapshot struct {
	st map[string]any
	// index is every thread the host has; nil when the host answered its whole
	// state (one from before the index). was is what the front held when it asked.
	index map[string]bool
	was   map[string]*threadDoc
	rest  []string // threads still to read, once the host is online
}

// getState reads what the front needs to show the host now: the state without
// its threads, and the open threads that differ from what it holds. rest are the
// settled ones that differ.
func (f *Front) getState(ctx context.Context, l *link) (snapshot, error) {
	f.mu.Lock()
	was := maps.Clone(l.raw)
	f.mu.Unlock()
	st, err := f.readState(ctx, l, "/api/state?index=1")
	if err != nil {
		return snapshot{}, err
	}
	list, listed := st["index"].([]any)
	if !listed {
		return snapshot{st: st}, nil // the whole state, or no threads at all
	}
	delete(st, "index")
	type entry struct {
		id      string
		rev     int64
		settled bool
	}
	s := snapshot{st: st, was: was, index: make(map[string]bool, len(list))}
	var want []entry
	for _, x := range list {
		m, _ := x.(map[string]any)
		id, _ := m["id"].(string)
		if id == "" {
			continue
		}
		s.index[id] = true
		state, _ := m["state"].(string)
		// The state too: attention can move with the clock, under the same rev.
		if d := was[id]; d == nil || d.rev != revOf(m) || d.state != state {
			want = append(want, entry{id, revOf(m), state == string(core.Settled) || state == string(core.Archived)})
		}
	}
	slices.SortFunc(want, func(a, b entry) int { return cmp.Compare(b.rev, a.rev) }) // the newest first
	var open []string
	for _, e := range want {
		if e.settled {
			s.rest = append(s.rest, e.id)
		} else {
			open = append(open, e.id)
		}
	}
	return s, f.readThreads(ctx, l, open, was, false)
}

func (f *Front) readState(ctx context.Context, l *link, path string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, hostReadTimeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", l.base.String()+path, nil)
	resp, err := l.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("/api/state: %s", resp.Status)
	}
	return decodeState(resp.Body)
}

// readThreads reads the threads ids and keeps each batch as it comes. tell: the
// clients get them too (they hold the older copies and do not read again).
func (f *Front) readThreads(ctx context.Context, l *link, ids []string, was map[string]*threadDoc, tell bool) error {
	if len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	batches := make(chan []string)
	var wg sync.WaitGroup
	for range min(deltaReads, (len(ids)+deltaBatch-1)/deltaBatch) {
		wg.Go(func() {
			for b := range batches {
				if ctx.Err() != nil {
					continue
				}
				// A host that does not know only=threads sends the rest of its state too.
				st, err := f.readState(ctx, l, "/api/state?only=threads&ids="+strings.Join(b, ","))
				if err != nil {
					cancel(err)
					continue
				}
				f.keepRead(l, threadDocs(st), was, tell)
			}
		})
	}
	for b := range slices.Chunk(ids, deltaBatch) {
		batches <- b
	}
	close(batches)
	wg.Wait()
	return context.Cause(ctx)
}

// keepRead takes threads read from the host. One that changed on the live stream
// since the front asked (it is not the copy in was) keeps the newer of the two;
// else the host's wins, also with a lower rev (its clock went back).
func (f *Front) keepRead(l *link, docs, was map[string]*threadDoc, tell bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, d := range docs {
		old := l.raw[id]
		if old != nil && old != was[id] && old.rev >= d.rev {
			delete(l.unread, id)
			f.noticesLocked(l, id, old)
			continue
		}
		f.returnedLocked(l, old, d)
		if l.raw == nil {
			l.raw = map[string]*threadDoc{}
		}
		l.raw[id] = d
		delete(l.unread, id)
		l.dirty = true
		f.noticesLocked(l, id, d)
		f.wait.poke()
		if tell {
			f.sendThreadLocked(l, d)
		}
	}
}

// returnedLocked: a thread whose attention changed while the front was not
// following the host (an outage, a front restart) still notifies.
func (f *Front) returnedLocked(l *link, old, d *threadDoc) {
	if old == nil || d.rev <= old.rev || f.opt.Push == nil {
		return
	}
	prev, next := old.m(), d.m()
	f.noticeLocked(l, prev, next)
	f.deployLocked(l, prev, next)
}

func (f *Front) sendThreadLocked(l *link, d *threadDoc) {
	m := d.m()
	if m == nil {
		return
	}
	m["host"] = f.idOfLocked(l)
	if b, err := json.Marshal(m); err == nil {
		f.hub.PublishThread(b, m)
	}
}

// threadsLocked are l's threads after the read s: those the host lists, and those
// the live stream brought since the front asked.
func (s snapshot) threadsLocked(l *link) map[string]*threadDoc {
	raw := make(map[string]*threadDoc, len(s.index))
	for id, d := range l.raw {
		if s.index[id] || s.was[id] != d {
			raw[id] = d
		}
	}
	return raw
}

// readRest reads the threads that getState left for later.
func (f *Front) readRest(ctx context.Context, l *link, s snapshot, tell bool) error {
	if len(s.rest) == 0 {
		return nil
	}
	at := time.Now()
	if err := f.readThreads(ctx, l, s.rest, s.was, tell); err != nil {
		return err
	}
	f.opt.Logf("front: host %s: %d settled threads read in %s", l.name(), len(s.rest), time.Since(at).Round(time.Millisecond))
	return nil
}

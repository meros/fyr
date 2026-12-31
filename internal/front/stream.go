package front

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/meros/fyr/internal/peerlink"
	"github.com/meros/fyr/internal/retry"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/meros/fyr/internal/stream"
)

// followOne follows a host until ctx ends or the host is dropped (removed from
// the roster).
func (f *Front) followOne(ctx context.Context, l *link) {
	lctx, cancel := context.WithCancel(ctx)
	f.mu.Lock()
	l.cancel, l.ctx = cancel, lctx
	gone := l.gone
	f.mu.Unlock()
	if gone {
		cancel()
		return
	}
	f.follow(lctx, l)
}

func (f *Front) follow(ctx context.Context, l *link) {
	backoff := retry.Backoff{Min: f.opt.MinBackoff, Max: 15 * time.Second}
	for {
		start := time.Now()
		up, stop := l.nextUp()
		err := f.session(ctx, l)
		if ctx.Err() != nil {
			stop()
			return
		}
		f.mu.Lock()
		was := l.online
		f.mu.Unlock()
		if was {
			// A stream that ends (the host dropped a slow subscriber, or it
			// restarts) is tried again at once; the mark waits for that try.
			// A network blip (a dead pooled connection, a link that resets
			// as the Mac wakes) fails the first try too, and the host answers
			// a second later: the dot waits for two more tries, a pause apart.
			for try := 0; try < 3; try++ {
				if try > 0 {
					select {
					case <-ctx.Done():
						stop()
						return
					case <-up:
					case <-time.After(f.opt.MinBackoff << try):
					}
				}
				stop()
				up, stop = l.nextUp()
				if err = f.session(ctx, l); ctx.Err() != nil {
					stop()
					return
				}
			}
		}
		f.setOffline(l, err)
		if time.Since(start) > 30*time.Second {
			backoff.Reset()
		}
		select {
		case <-ctx.Done():
		case <-up: // the link to the host came up since the last try (V0.link-wake)
			backoff.Reset()
		case <-time.After(backoff.Next()):
		}
		stop()
		if ctx.Err() != nil {
			return
		}
	}
}

// nextUp is closed when the peer link to the host next comes up; never for a
// host with no peer link.
func (l *link) nextUp() (<-chan struct{}, func()) {
	if l.lt != nil {
		if p := l.lt.peer.Load(); p != nil {
			return p.mesh.NextUp(p.id)
		}
	}
	return nil, func() {}
}

// wakeLinks dials the hosts that have no link now: a client opened its stream,
// so someone looks (V0.link-wake).
func (f *Front) wakeLinks() {
	f.mu.Lock()
	var m *peerlink.Mesh
	for _, l := range f.all() {
		if l.lt == nil || l.gone {
			continue
		}
		if p := l.lt.peer.Load(); p != nil && !p.mesh.Up(p.id) {
			m = p.mesh
			break
		}
	}
	f.mu.Unlock()
	if m != nil {
		m.Wake()
	}
}

const (
	// hostCallTimeout bounds one write or small call to a host.
	hostCallTimeout = 10 * time.Second
	// hostReadTimeout bounds a read of a host's state or settings.
	hostReadTimeout = 30 * time.Second
	// tailnetLookupTimeout bounds the lookup of a node on the tailnet during sign-in.
	tailnetLookupTimeout = 3 * time.Second
)

// idle is how long a stream may stay silent (the host pings every
// stream.PingEvery; an older host every 25 s)
// before the front counts the host as gone.
const (
	idle          = 60 * time.Second
	maxStreamLine = 32 << 20
)

// readLine reads a single '\n'-terminated line from rd, returning an error if
// the line exceeds limit bytes.
func readLine(rd *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		frag, err := rd.ReadSlice('\n')
		if len(out)+len(frag) > limit {
			return nil, fmt.Errorf("stream line exceeds %d bytes", limit)
		}
		if err == nil {
			if out == nil {
				return frag, nil
			}
			return append(out, frag...), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			out = append(out, frag...)
			continue
		}
		return nil, err
	}
}

// session subscribes to the host's stream, loads its state and follows it
// until the stream ends (subscribe first, then the snapshot, as the client
// does: nothing is lost between them).
func (f *Front) session(ctx context.Context, l *link) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	watchdog := time.AfterFunc(idle, cancel)
	defer watchdog.Stop()
	req, _ := http.NewRequestWithContext(ctx, "GET", l.base.String()+"/api/stream", nil)
	req.Header.Set("Accept-Encoding", "identity") // each frame at once
	resp, err := l.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("stream: %s", resp.Status)
	}
	rd := bufio.NewReader(resp.Body)
	next := func() (string, []byte, error) {
		var ev string
		var data []byte
		for {
			line, err := readLine(rd, maxStreamLine)
			if err != nil {
				return "", nil, err
			}
			watchdog.Reset(idle)
			line = bytes.TrimRight(line, "\r\n")
			switch {
			case bytes.HasPrefix(line, []byte("event: ")):
				ev = string(line[7:])
			case bytes.HasPrefix(line, []byte("data: ")):
				data = append([]byte(nil), line[6:]...)
			case len(line) == 0 && ev != "":
				return ev, data, nil
			}
		}
	}
	ev, _, err := next()
	if err != nil {
		return err
	}
	if ev != "hello" {
		return fmt.Errorf("stream began with %q, not hello", ev)
	}
	f.mu.Lock()
	l.takes = nil // the host may have changed its mind while the front did not hear it
	f.mu.Unlock()
	st, err := f.getState(ctx, l)
	if err != nil {
		return err
	}
	// The settled threads that differ come beside the live stream. A batch that
	// fails ends the session, and the next one goes on from what is kept.
	tell := f.loadRead(l, st)
	var restErr error
	var rest sync.WaitGroup
	defer func() { cancel(); rest.Wait() }()
	rest.Go(func() {
		if restErr = f.readRest(ctx, l, st, tell); restErr != nil {
			cancel()
		}
	})
	// The host patches against what it sent on this connection.
	conn := map[string]map[string]any{}
	for {
		ev, data, err := next()
		if err != nil {
			cancel()
			rest.Wait()
			if restErr != nil && !errors.Is(restErr, context.Canceled) {
				return restErr
			}
			return err
		}
		f.apply(ctx, l, conn, ev, data)
	}
}

func (f *Front) get(ctx context.Context, l *link, path string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, hostReadTimeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", l.base.String()+path, nil)
	resp, err := l.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: %s", path, resp.Status)
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber() // revs are nanosecond counts above 2^53
	return dec.Decode(v)
}

func decode(b []byte) (map[string]any, error) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	err := dec.Decode(&m)
	return m, err
}

func revOf(m map[string]any) int64 {
	switch v := m["rev"].(type) {
	case json.Number:
		n, _ := v.Int64()
		return n
	case float64:
		return int64(v)
	case int64:
		return v
	}
	return 0
}

// load takes a host's whole state.
func (f *Front) load(l *link, st map[string]any) { f.loadRead(l, snapshot{st: st}) }

// loadRead takes a host's state after (re)connecting: the host is online. It
// reports that the clients still hold the older threads and were sent what
// differs, so that they need the threads in s.rest too.
func (f *Front) loadRead(l *link, s snapshot) (tell bool) {
	st := s.st
	f.mu.Lock()
	defer f.mu.Unlock()
	was, relinked := held{l.raw, l.projects, l.env}, l.online // V0.front-relink
	env := map[string]any{}
	for _, k := range []string{"actions", "profiles", "deploy", "stall", "user", "host", "hostId", "hostOrder", "machine", "os", "hostMarks", "agentMark", "update", "trains", "freeze", "wake", "projectGroups", "groupProviders", "goals", "stacks", "liveSlots", "capabilities"} {
		if v, ok := st[k]; ok {
			env[k] = v
		}
	}
	goals := l.goals
	l.setEnv(env)
	f.pinLocked(l)
	var raw map[string]*threadDoc
	if s.index != nil { // its threads are kept already (keepRead)
		raw = s.threadsLocked(l)
		was.raw = s.was
	} else {
		raw = threadDocs(st)
		for id, d := range raw {
			// a stalled host's state is loaded beside its live
			// stream; a newer frame taken meanwhile is kept.
			if old := l.raw[id]; old != nil && old.rev > d.rev {
				raw[id] = old
			} else {
				f.returnedLocked(l, old, d)
			}
		}
	}
	l.raw = raw
	l.unread = make(map[string]bool, len(s.rest))
	for _, id := range s.rest {
		l.unread[id] = true
	}
	f.goalsLocked(l, goals)
	f.rearmPendingLocked(l, time.Now())
	f.noticesReadLocked(l)
	f.wait.poke()
	l.dirty = true
	// as for threads, a newer copy of a project taken
	// from the live stream meanwhile is kept over the snapshot's.
	olds := make(map[any]map[string]any, len(l.projects))
	for _, p := range l.projects {
		olds[p["id"]] = p
	}
	l.projects = nil
	ps, _ := st["projects"].([]any)
	for _, x := range ps {
		if p, ok := x.(map[string]any); ok {
			if old := olds[p["id"]]; old != nil && revOf(old) > revOf(p) {
				l.projects = append(l.projects, old)
				continue
			}
			l.projects = append(l.projects, f.stampProject(l, p))
		}
	}
	if !l.online {
		f.opt.Logf("front: host %s online (%d threads)", l.name(), len(raw))
	}
	l.online, l.since, l.err = true, time.Now(), ""
	f.catchUpLocked(l)
	f.catchUpMarksLocked(l)
	f.catchUpGroupsLocked(l) // decision 0047: before syncLinksLocked so deleted groups materialize cleanly
	f.syncLinksLocked()      // decision 0034
	f.publishGroupsLocked()
	f.publishHostsLocked()
	if relinked { // it never showed as offline: no client reads its state again
		return f.relinkedLocked(l, was, len(s.rest))
	}
	return false
}

func (f *Front) stampProject(l *link, p map[string]any) map[string]any {
	out := make(map[string]any, len(p)+1)
	for k, v := range p {
		out[k] = v
	}
	out["host"] = l.name()
	return out
}

// apply takes one frame of a host's stream.
func (f *Front) apply(ctx context.Context, l *link, conn map[string]map[string]any, ev string, data []byte) {
	switch ev {
	case "thread":
		m, err := decode(data)
		if err != nil {
			return
		}
		id, _ := m["id"].(string)
		conn[id] = m
		f.take(l, m)
	case "thread.patch":
		p, err := decode(data)
		if err != nil {
			return
		}
		id, _ := p["id"].(string)
		base, _ := p["base"].(json.Number)
		b, _ := base.Int64()
		patch, _ := p["patch"].(map[string]any)
		var m map[string]any
		if c := conn[id]; c != nil && revOf(c) == b && patch != nil {
			m = stream.ApplyMergePatch(c, patch)
		} else if err := f.get(ctx, l, "/api/threads/"+url.PathEscape(id), &m); err != nil {
			return
		}
		conn[id] = m
		f.take(l, m)
	case "project":
		p, err := decode(data)
		if err != nil {
			return
		}
		f.mu.Lock()
		if p["deleted"] == true { // the host deleted it
			kept := l.projects[:0]
			for _, x := range l.projects {
				if x["id"] != p["id"] {
					kept = append(kept, x)
				}
			}
			l.projects, l.dirty = kept, true
			f.publishFrameLocked(l, "project", data)
			f.mu.Unlock()
			return
		}
		sp := f.stampProject(l, p)
		replaced, stale := false, false
		for i, x := range l.projects {
			if x["id"] == sp["id"] {
				// the host builds a project's frame
				// after its write lets go of the engine, so two writes at
				// once can send their copies in the wrong order. Each copy
				// carries the rev it was read at; the higher one is kept, as
				// the client does (#42) and take does for threads.
				if revOf(x) > revOf(sp) {
					stale = true
				} else {
					l.projects[i] = sp
				}
				replaced = true
			}
		}
		if stale {
			f.mu.Unlock()
			return
		}
		if !replaced {
			l.projects = append([]map[string]any{sp}, l.projects...)
		}
		l.dirty = true
		f.syncLinksLocked() // decision 0034
		// The host's own project; the frame names its host by id.
		f.publishFrameLocked(l, "project", data)
		f.mu.Unlock()
	case "hostMarks": // the host keeps newer host marks
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			l.env["hostMarks"] = d
			l.dirty = true
			f.publishMarksLocked()
			f.mu.Unlock()
		}
	case "agentMark": // the host's agent set its mark, or a setup run started
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			l.env["agentMark"] = d
			l.dirty = true
			f.publishMarksLocked()
			f.mu.Unlock()
		}
	case "update": // the host's update state, on its row in Settings → Hosts
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			l.env["update"] = d
			l.dirty = true
			f.publishHostsLocked()
			f.mu.Unlock()
		}
	case "freeze": // the owner froze or thawed all work on the host
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			if d["on"] == true {
				l.env["freeze"] = d
			} else {
				delete(l.env, "freeze")
			}
			l.dirty = true
			f.publishHostsLocked()
			f.mu.Unlock()
		}
	case "wake": // the host's sleep hold (V0.sleep-hold)
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			if p, _ := d["phase"].(string); p != "" {
				l.env["wake"] = d
			} else {
				delete(l.env, "wake")
			}
			l.dirty = true
			f.publishHostsLocked()
			f.mu.Unlock()
		}
	case "hostOrder": // the host keeps a newer host order
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			l.env["hostOrder"] = d
			l.dirty = true
			f.publishHostsLocked()
			f.mu.Unlock()
		}
	case stream.FrameProjectGroups: // decision 0047: replicated project groups updated on a host
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			l.env["projectGroups"] = d["groups"]
			l.dirty = true
			f.catchUpGroupsLocked(l)
			f.publishGroupsLocked()
			f.mu.Unlock()
		}
	case stream.FrameGroupProviders: // decision 0047: host-local group provider policies updated
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			l.env["groupProviders"] = d["groupProviders"]
			l.dirty = true
			f.publishFrameLocked(l, ev, data)
			f.publishHostsLocked()
			f.mu.Unlock()
		}
	case "deploy":
		// A deploy is per host (the drain runs on the host). Every
		// host's goes out with its id; the client's banner is the one of the
		// host the front runs in (decision 0031 2.6).
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			l.env["deploy"] = d
			l.dirty = true
			f.mu.Unlock()
		}
		f.publishFrame(l, ev, data)
	case "stall":
		// every host's stall shows, named by its host.
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			l.env["stall"] = d
			l.dirty = true
			f.publishFrameLocked(l, ev, data) // named by its host's id
			f.mu.Unlock()
			// a host that reports a stall and then does not answer
			// is offline until it does.
			what, _ := d["what"].(string)
			f.suspect(l, "the host reported a stall: "+what)
		}
	case stream.FrameTrains: // the host's trains, a list; kept for a reload
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			if ts, _ := d["trains"].([]any); len(ts) > 0 {
				l.env["trains"] = ts
			} else {
				delete(l.env, "trains")
			}
			l.dirty = true
			f.mu.Unlock()
		}
		f.publishFrame(l, ev, data)
	case stream.FrameGoals: // the host's goals, a list; kept for a reload
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			was := l.goals
			l.env["goals"], l.goals = d["goals"], goalsOf(d["goals"])
			f.goalsLocked(l, was)
			f.wait.poke()
			l.dirty = true
			f.mu.Unlock()
		}
		f.publishFrame(l, ev, data)
	case stream.FrameStacks: // decision 0054: the host's stacks, a list; kept for a reload
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			if ss, _ := d["stacks"].([]any); len(ss) > 0 {
				l.env["stacks"] = ss
			} else {
				delete(l.env, "stacks")
			}
			l.dirty = true
			f.mu.Unlock()
		}
		f.publishFrame(l, ev, data)
	case stream.FrameLiveSlots: // decision 0054: the host's active live slots; kept for a reload
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			if ls, _ := d["liveSlots"].([]any); len(ls) > 0 {
				l.env["liveSlots"] = ls
			} else {
				delete(l.env, "liveSlots")
			}
			l.dirty = true
			f.mu.Unlock()
		}
		f.publishFrame(l, ev, data)
	case stream.FrameQuotaReset: // push if the thread still waits after the window reset
		if d, err := decode(data); err == nil {
			f.mu.Lock()
			f.quotaResetLocked(l, d)
			f.mu.Unlock()
		}
	case stream.FrameMark: // the copy holds what the host sent before it
		var m stream.Mark
		if json.Unmarshal(data, &m) == nil && l.lt != nil {
			l.lt.heard.Store(m.N)
		}
	case "ping": // the host's keepalive; the front's own stream pings its browsers
	case stream.FrameEvent:
		f.decisionClosed(l, data)
		f.publishFrame(l, ev, data)
	default: // anything newer: the client ignores what it does not know
		f.publishFrame(l, ev, data)
	}
}

// take stores a newer version of a host's thread and publishes it.
func (f *Front) take(l *link, m map[string]any) {
	id, _ := m["id"].(string)
	if id == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	old := l.raw[id]
	if old != nil && revOf(m) < old.rev {
		return
	}
	// A push compares only the attention state, which the doc keeps: decode the
	// old thread only when that changed.
	if f.opt.Push != nil && old != nil && old.state != attentionOf(m) {
		f.noticeLocked(l, old.m(), m)
	}
	if old != nil && l.goalHolding(id, time.Now()) != nil {
		f.deployLocked(l, old.m(), m)
	}
	_, d := threadDocOf(m)
	if d == nil {
		return
	}
	l.raw[id] = d
	l.dirty = true
	f.noticesLocked(l, id, d)
	f.wait.poke()
	// The host's own thread, whole, named by its host. Encoded from m and
	// handed to the streams decoded, rather than decoding d.b again. A copy of
	// the top level: m stays the connection's base for the next patch.
	out := make(map[string]any, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	out["host"] = f.idOfLocked(l)
	if b, err := json.Marshal(out); err == nil {
		f.hub.PublishThread(b, out)
	}
}

// setOffline marks a host unreachable: its threads stay, marked read-only.
func (f *Front) setOffline(l *link, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if l.online || l.since.IsZero() {
		l.since = time.Now()
		msg := "unreachable"
		if err != nil {
			msg = err.Error()
		}
		f.opt.Logf("front: host %s offline: %s", l.name(), msg)
	}
	l.online = false
	l.dirty = true
	l.err = "unreachable"
	if err != nil && !errors.Is(err, io.EOF) {
		l.err = err.Error()
	}
	f.publishHostsLocked() // the client reads "offline, read-only" from hosts[]
}

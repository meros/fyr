package peerlink

// A wait between dials ends early when there is a reason to think the next one
// works (V0.link-wake): this computer's network changed, it slept, or someone
// opened a screen that shows a member with no link.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"time"
)

const (
	quickFor  = time.Minute     // a lost link is dialled quickly for this long
	quickWait = 2 * time.Second // the longest wait between dials meanwhile
	wakeGap   = 5 * time.Second // Wake does nothing when the last one is newer
	// NetworkEvery is how often WatchNetwork looks at this computer's own
	// addresses and clock. It sends nothing.
	NetworkEvery = 5 * time.Second
	sleptFor     = 10 * time.Second // the clock ran this far past a tick: the computer slept
)

// errAnswer is why a link that no longer answers was closed.
var errAnswer = errors.New("the peer did not answer in time")

// Wake dials the members with no link now, and starts their waits from the
// shortest again: someone looks. At most once in wakeGap.
func (m *Mesh) Wake() { m.wake(false) }

// NetworkChanged is Wake for a network that may work again. The dials stay
// quick for a minute, and each link that is up must answer.
func (m *Mesh) NetworkChanged() {
	m.wake(true)
	m.mu.Lock()
	var up []*Link
	for _, l := range m.links {
		up = append(up, l)
	}
	m.mu.Unlock()
	for _, l := range up {
		go l.probe(PingTimeout)
	}
}

func (m *Mesh) wake(network bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if network {
		m.quickUntil = now.Add(quickFor)
	} else if now.Sub(m.wokenAt) < wakeGap {
		return
	}
	m.wokenAt = now
	close(m.woken)
	m.woken = make(chan struct{})
}

// wakes is closed at the next wake.
func (m *Mesh) wakes() <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.woken
}

// quick reports whether dials are quick now: a link was just lost or the
// network just changed.
func (m *Mesh) quick(lost time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	return now.Before(m.quickUntil) || !lost.IsZero() && now.Sub(lost) < quickFor
}

// NextUp is closed when a link to the peer next comes up. stop gives it back.
func (m *Mesh) NextUp(id string) (up <-chan struct{}, stop func()) {
	w := make(chan struct{})
	m.mu.Lock()
	m.waiters[id] = append(m.waiters[id], w)
	m.mu.Unlock()
	return w, func() { m.removeWaiter(id, w) }
}

// probe pings the peer and closes the link when nothing at all was read from it
// within limit. A slow link that still delivers is left alone.
func (l *Link) probe(limit time.Duration) {
	before := l.read.Load()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://peer.link"+pingPath, nil)
	resp, err := l.RoundTrip(req)
	if err == nil {
		resp.Body.Close()
		return
	}
	if ctx.Err() != nil && l.read.Load() == before {
		l.closeFor(errAnswer)
	}
}

// WatchNetwork calls changed when this computer got an address it did not have
// or slept, until ctx ends. addrs and now are nil outside tests.
func WatchNetwork(ctx context.Context, every time.Duration, addrs func() []string, now func() time.Time, changed func()) {
	if addrs == nil {
		addrs = localAddrs
	}
	if now == nil {
		now = time.Now
	}
	had, at := addrs(), now().Round(0) // Round(0): the wall clock, the other one stops during sleep
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		have, n := addrs(), now().Round(0)
		gained := slices.ContainsFunc(have, func(a string) bool { return !slices.Contains(had, a) })
		slept := n.Sub(at) > every+sleptFor
		had, at = have, n
		if gained || slept {
			changed()
		}
	}
}

// localAddrs are this computer's addresses that reach beyond one network cable.
func localAddrs() []string {
	as, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range as {
		if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
			out = append(out, n.IP.String())
		}
	}
	return out
}

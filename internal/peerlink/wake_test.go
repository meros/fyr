package peerlink

// V0.link-wake: what ends a wait between dials.

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// sleepy is a mesh whose one member refuses, with waits of an hour. dials
// counts the tries; answer lets the next ones through.
func sleepy(t *testing.T) (m *Mesh, peer *node, dials *atomic.Int32, answer *atomic.Bool) {
	t.Helper()
	peer = newNode(t)
	k := key(t)
	dials, answer = &atomic.Int32{}, &atomic.Bool{}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().String()
	ln.Close()
	p := peer.peerOf(peer, true)
	m = New(Config{Key: k, MinBackoff: time.Hour, MaxBackoff: time.Hour, DialTimeout: 2 * time.Second,
		Handler: peer.mesh.cfg.Handler,
		Dialer: &Dialer{Key: k, Resolve: func(string) string {
			dials.Add(1)
			if answer.Load() {
				return ""
			}
			return dead
		}},
		Members: func() []Peer { return []Peer{p} }})
	peer.setMembers(Peer{ID: k.ID(), Key: k.Public, Name: "sleepy"})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go m.Run(ctx)
	waitFor(t, "the first dial to fail", func() bool { return m.Status(p.ID).State == "down" && m.Status(p.ID).Err != nil })
	return
}

func TestWakeEndsTheWaitBetweenDials(t *testing.T) {
	t.Parallel()
	m, peer, _, answer := sleepy(t)
	up, stop := m.NextUp(peer.key.ID())
	defer stop()
	answer.Store(true)
	m.Wake()
	select {
	case <-up:
	case <-time.After(10 * time.Second):
		t.Fatal("no link after a wake")
	}
}

func TestWakesCloseTogetherDialOnce(t *testing.T) {
	t.Parallel()
	m, _, dials, _ := sleepy(t)
	n := dials.Load()
	m.Wake()
	waitFor(t, "a dial after the wake", func() bool { return dials.Load() > n })
	woken := m.wakes()
	for range 100 {
		m.Wake()
	}
	select {
	case <-woken:
		t.Error("a wake right after another dialled again")
	default:
	}
}

// A lost link is dialled within seconds, however long the usual waits are.
func TestDialsAreQuickAfterALoss(t *testing.T) {
	t.Parallel()
	m, _, _, _ := sleepy(t)
	if m.quick(time.Time{}) {
		t.Error("quick with nothing lost")
	}
	if !m.quick(time.Now()) || m.quick(time.Now().Add(-2*quickFor)) {
		t.Error("a loss is quick for its first minute only")
	}
	m.NetworkChanged()
	if !m.quick(time.Time{}) {
		t.Error("not quick after the network changed")
	}
}

// After a change of the network a link that no longer delivers is closed, and
// says why; one that answers stays.
func TestAProbeClosesOnlyASilentLink(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	a.setMembers(a.peerOf(b, true))
	b.setMembers(b.peerOf(a, false))
	waitFor(t, "the link", func() bool { return a.mesh.Up(b.key.ID()) && b.mesh.Up(a.key.ID()) })
	a.mesh.mu.Lock()
	l := a.mesh.links[b.key.ID()]
	a.mesh.mu.Unlock()
	l.probe(5 * time.Second)
	if l.Why() != nil {
		t.Fatalf("a link that answers was closed: %v", l.Why())
	}
	l.probe(0) // no time to answer: silent
	if l.Why() != errAnswer {
		t.Fatalf("why = %v, want %v", l.Why(), errAnswer)
	}
}

func TestWatchNetwork(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	addrs, now := []string{"192.0.2.1"}, time.Unix(1e9, 0)
	set := func(d time.Duration, as ...string) {
		mu.Lock()
		defer mu.Unlock()
		addrs, now = as, now.Add(d)
	}
	var looks, changes atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go WatchNetwork(ctx, time.Millisecond, func() []string {
		mu.Lock()
		defer mu.Unlock()
		looks.Add(1)
		return addrs
	}, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}, func() { changes.Add(1) })
	step := func(what string, want int32, d time.Duration, as ...string) {
		t.Helper()
		set(d, as...)
		n := looks.Load()
		waitFor(t, "two looks", func() bool { return looks.Load() > n+2 })
		if got := changes.Load(); got != want {
			t.Fatalf("%s: %d changes, want %d", what, got, want)
		}
	}
	waitFor(t, "the first look", func() bool { return looks.Load() > 1 })
	step("nothing", 0, 0, "192.0.2.1")
	step("an address lost", 0, 0)
	step("an address gained", 1, 0, "192.0.2.7")
	step("slept", 2, time.Hour, "192.0.2.7")
}

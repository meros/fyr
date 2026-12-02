package front

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
	"github.com/meros/fyr/internal/stream"
)

// V0.notification-polish: a thread that finishes, starts again and finishes
// inside the wait sends one push, not one per finish.
func TestFrontPushesOnceForATurnThatEndsTwice(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	p := &fakePush{}
	const wait = 1500 * time.Millisecond
	fs := startFront(t, Options{Push: p, NotifyDelay: wait}, HostConfig{Name: "a", URL: a.hs.URL})
	online(t, fs.URL, 1)
	id := create(t, fs.URL, "a", "twice")
	state := func(want string) {
		t.Helper()
		eventually(t, want+" on the front", func() bool {
			at, _ := threadOf(getState(t, fs.URL), id)["attention"].(map[string]any)
			return at["state"] == want
		})
	}
	set := func(running bool) {
		coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
			th.Decisions, th.Running, th.Starting, th.ActivityAt = nil, running, nil, now
			return nil
		})
	}
	ask(a, id, "Which colour?")
	state("asking")
	start := time.Now()
	set(false)
	state("done")
	set(true)
	state("working")
	set(false)
	state("done")
	if time.Since(start) > wait/2 {
		t.Skip("the machine is too slow for this test's wait")
	}
	dones := func() (n int) {
		for _, pl := range p.payloads() {
			if pl.ThreadID == id && pl.State == "done" {
				n++
			}
		}
		return n
	}
	eventually(t, "the done push", func() bool { return dones() == 1 })
	time.Sleep(wait + 200*time.Millisecond)
	if n := dones(); n != 1 {
		t.Fatalf("%d done pushes for one finished thread", n)
	}
}

// V0.quota-reset-wake: when a host reports a quota reset for a thread, the
// front pushes after NotifyDelay if the thread still waits, and stays silent
// if the thread resumed working.
func TestFrontPushesOnQuotaResetWhenThreadStillWaits(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	p := &fakePush{}
	const wait = 80 * time.Millisecond
	fs := startFront(t, Options{Push: p, NotifyDelay: wait}, HostConfig{Name: "a", URL: a.hs.URL})
	online(t, fs.URL, 1)
	idWait := create(t, fs.URL, "a", "waiting thread")
	idRun := create(t, fs.URL, "a", "running thread")
	coretest.Patch(a.eng, idWait, func(th *core.Thread, now time.Time) []core.Event {
		th.Running, th.Starting, th.ActivityAt = false, nil, now
		return nil
	})
	coretest.Patch(a.eng, idRun, func(th *core.Thread, now time.Time) []core.Event {
		th.Running, th.Starting, th.ActivityAt = true, nil, now
		return nil
	})
	// The front's own copy must hold both states before the reset arrives:
	// getState reads through to the host and says nothing about it, and the
	// reset's timer reads that copy.
	eventually(t, "threads synced to front", func() bool {
		return fs.frontAttention(idWait) == "done" && fs.frontAttention(idRun) == "working"
	})
	a.eng.Hub.Send(stream.FrameQuotaReset, map[string]any{"threadId": idWait, "provider": "claude", "window": "5 h", "at": time.Now()})
	a.eng.Hub.Send(stream.FrameQuotaReset, map[string]any{"threadId": idRun, "provider": "claude", "window": "5 h", "at": time.Now()})
	eventually(t, "quota reset push for waiting thread", func() bool {
		for _, pl := range p.payloads() {
			if pl.ThreadID == idWait && pl.State == "quota" {
				return pl.Body == "Quota reset · The 5 h window reset; this thread still waits"
			}
		}
		return false
	})
	time.Sleep(wait + 80*time.Millisecond)
	for _, pl := range p.payloads() {
		if pl.ThreadID == idRun && pl.State == "quota" {
			t.Fatalf("pushed quota reset for a working thread: %+v", pl)
		}
	}
}

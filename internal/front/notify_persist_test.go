package front

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
	"github.com/meros/fyr/internal/stream"
)

func countPushes(p *fakePush, threadID, state string) int {
	n := 0
	for _, pl := range p.payloads() {
		if pl.ThreadID == threadID && pl.State == state {
			n++
		}
	}
	return n
}

// outOfReach is a NotifyDelay that no test here lives to see. A front with it
// never pushes a delayed push it planned itself, however slow the machine, so
// what a restart finds in the store does not depend on the clock. A test lets
// a deadline arrive with setDue, between two fronts.
const outOfReach = time.Hour

func pendingIn(t *testing.T, kv *memKV) []pendingPush {
	t.Helper()
	raw, err := kv.GetKV(pendingPushesKey)
	if err != nil {
		t.Fatal(err)
	}
	if raw == "" {
		return nil
	}
	var ps []pendingPush
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		t.Fatal(err)
	}
	return ps
}

// pendingFor is the stored push of one kind for a thread, nil when none waits.
func pendingFor(t *testing.T, kv *memKV, kind, thread string) *pendingPush {
	t.Helper()
	for _, p := range pendingIn(t, kv) {
		if p.Kind == kind && p.Thread == thread {
			return &p
		}
	}
	return nil
}

// setDue moves the deadline of the stored pushes for a thread. Call it only
// while no front runs: a front reads the store when it starts.
func setDue(t *testing.T, kv *memKV, thread string, due time.Time) {
	t.Helper()
	ps := pendingIn(t, kv)
	found := false
	for i := range ps {
		if ps[i].Thread == thread {
			ps[i].Due, found = due, true
		}
	}
	if !found {
		t.Fatalf("no stored push for thread %s: %+v", thread, ps)
	}
	b, err := json.Marshal(ps)
	if err != nil {
		t.Fatal(err)
	}
	if err := kv.SetKV(pendingPushesKey, string(b)); err != nil {
		t.Fatal(err)
	}
}

// delivered waits until no push waits in the store. A push that was sent is
// not in the store, so with this a later front has nothing to send again.
func delivered(t *testing.T, kv *memKV) {
	t.Helper()
	eventually(t, "no stored push left", func() bool { return len(pendingIn(t, kv)) == 0 })
}

// V0.persist-delayed-pushes, V0.persist-runtime-state: a delayed done push
// survives a front restart within NotifyDelay, still waits out its delay, and
// does not double-push on a later restart after it already fired.
func TestDelayedDonePushSurvivesRestart(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	kv := &memKV{}
	cacheDir := t.TempDir()
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f1.URL, 1)
	id := create(t, f1.URL, "a", "done-restart")
	ask(a, id, "Which colour?")
	eventually(t, "asking on f1", func() bool { return f1.frontAttention(id) == "asking" })

	coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
		th.Decisions, th.Running, th.Starting, th.ActivityAt = nil, false, nil, now
		return nil
	})
	eventually(t, "done on f1", func() bool { return f1.frontAttention(id) == "done" })
	f1.stop()

	planned := pendingFor(t, kv, pendingAttention, id)
	if planned == nil {
		t.Fatal("f1 stored no done push")
	}

	// A front that starts before the deadline keeps the push and its deadline.
	// It has taken up the stored pushes once the host is online.
	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f2.URL, 1)
	if kept := pendingFor(t, kv, pendingAttention, id); kept == nil || !kept.Due.Equal(planned.Due) {
		t.Fatalf("f2 changed the waiting push: %+v, want %+v", kept, planned)
	}
	f2.stop()

	// The deadline comes shortly after the next start.
	due := time.Now().Add(300 * time.Millisecond)
	setDue(t, kv, id, due)
	p3 := &fakePush{}
	f3 := startFront(t, Options{Push: p3, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	eventually(t, "done push from f3 after restart", func() bool { return countPushes(p3, id, "done") > 0 })
	if time.Now().Before(due) {
		t.Fatal("f3 pushed before the deadline")
	}
	delivered(t, kv)
	f3.stop()

	// A restart after delivery must not double-push.
	p4 := &fakePush{}
	f4 := startFront(t, Options{Push: p4, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f4.URL, 1)
	delivered(t, kv)
	for i, want := range []int{0, 0, 1, 0} {
		if n := countPushes([]*fakePush{p1, p2, p3, p4}[i], id, "done"); n != want {
			t.Fatalf("f%d sent %d done pushes, want %d", i+1, n, want)
		}
	}
}

// V0.persist-delayed-pushes, V0.persist-runtime-state: a delayed blocked push
// whose deadline passes while the front is down fires once the host reconnects,
// and never double-pushes on another restart.
func TestDelayedBlockedPushDueDuringRestartFiresOnReconnect(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	kv := &memKV{}
	cacheDir := t.TempDir()
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f1.URL, 1)
	id := create(t, f1.URL, "a", "blocked-restart")
	eventually(t, "synced on f1", func() bool { return f1.frontAttention(id) != "" })

	coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
		th.Running, th.Starting = false, nil
		th.Offers = []core.ActionSpec{{ID: "r1", Request: true, Why: "run check"}}
		th.ActivityAt = now
		return nil
	})
	eventually(t, "blocked on f1", func() bool { return f1.frontAttention(id) == "blocked" })
	f1.stop()

	setDue(t, kv, id, time.Now().Add(-time.Second)) // it passed while no front ran
	if n := countPushes(p1, id, "blocked"); n != 0 {
		t.Fatalf("stopped f1 pushed: %d", n)
	}

	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f2.URL, 1)
	eventually(t, "overdue blocked push from f2 after reconnect", func() bool { return countPushes(p2, id, "blocked") > 0 })
	delivered(t, kv)
	if n := countPushes(p2, id, "blocked"); n != 1 {
		t.Fatalf("want 1 blocked push from f2, got %d", n)
	}
	f2.stop()

	p3 := &fakePush{}
	f3 := startFront(t, Options{Push: p3, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f3.URL, 1)
	delivered(t, kv)
	if n := countPushes(p3, id, "blocked"); n != 0 {
		t.Fatalf("double-pushed blocked after restart: %d", n)
	}
}

// V0.persist-delayed-pushes, V0.persist-runtime-state: a pending done push is
// cancelled if the owner sees or replies to the thread during the restart or
// after restart before the deadline.
func TestDelayedDonePushCancelledWhenSeenOrRepliedAcrossRestart(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	kv := &memKV{}
	cacheDir := t.TempDir()
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f1.URL, 1)
	idSeenDuring := create(t, f1.URL, "a", "seen-during")
	idRepliedDuring := create(t, f1.URL, "a", "replied-during")
	idSeenAfter := create(t, f1.URL, "a", "seen-after")

	for _, id := range []string{idSeenDuring, idRepliedDuring, idSeenAfter} {
		ask(a, id, "Ready?")
		eventually(t, "asking on f1", func() bool { return f1.frontAttention(id) == "asking" })
	}
	for _, id := range []string{idSeenDuring, idRepliedDuring, idSeenAfter} {
		coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
			th.Decisions, th.Running, th.Starting, th.ActivityAt = nil, false, nil, now
			return nil
		})
		eventually(t, "done on f1", func() bool { return f1.frontAttention(id) == "done" })
	}
	f1.stop()

	// While the front is down: owner sees one thread and replies to another.
	if _, err := a.eng.Apply(core.Input{Source: core.FromOwner, Kind: "thread.markSeen", Thread: idSeenDuring}); err != nil {
		t.Fatal(err)
	}
	coretest.Patch(a.eng, idRepliedDuring, func(th *core.Thread, now time.Time) []core.Event {
		th.Running, th.RunStartedAt, th.ActivityAt = true, &now, now
		return nil
	})

	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f2.URL, 1)
	// After restart, before the deadline: owner sees the third thread.
	if ps := pendingIn(t, kv); len(ps) != 1 || ps[0].Thread != idSeenAfter {
		t.Fatalf("want only the push for the unseen thread to wait, got %+v", ps)
	}
	if _, err := a.eng.Apply(core.Input{Source: core.FromOwner, Kind: "thread.markSeen", Thread: idSeenAfter}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "seen-after synced on f2", func() bool { return f2.frontAttention(idSeenAfter) == "seen" })
	delivered(t, kv)
	for _, id := range []string{idSeenDuring, idRepliedDuring, idSeenAfter} {
		if n := countPushes(p1, id, "done") + countPushes(p2, id, "done"); n != 0 {
			t.Fatalf("pushed done for thread %s that was already seen/replied: %d", id, n)
		}
	}
}

// V0.persist-delayed-pushes, V0.persist-runtime-state, V0.quota-reset-wake: a
// delayed quota-reset push survives a front restart even though the host does
// not emit the reset frame again, and is cancelled if the thread resumed
// working before delivery.
func TestQuotaResetPushSurvivesRestart(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	kv := &memKV{}
	cacheDir := t.TempDir()
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f1.URL, 1)
	idWait := create(t, f1.URL, "a", "quota-wait")
	idResume := create(t, f1.URL, "a", "quota-resume")
	for _, id := range []string{idWait, idResume} {
		coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
			th.Running, th.Starting, th.ActivityAt = false, nil, now
			return nil
		})
	}
	eventually(t, "both done on f1", func() bool {
		return f1.frontAttention(idWait) == "done" && f1.frontAttention(idResume) == "done"
	})

	a.eng.Hub.Send(stream.FrameQuotaReset, map[string]any{"threadId": idWait, "provider": "claude", "window": "5 h", "at": time.Now()})
	a.eng.Hub.Send(stream.FrameQuotaReset, map[string]any{"threadId": idResume, "provider": "claude", "window": "5 h", "at": time.Now()})
	eventually(t, "both resets stored by f1", func() bool {
		return pendingFor(t, kv, pendingQuota, idWait) != nil && pendingFor(t, kv, pendingQuota, idResume) != nil
	})
	f1.stop()

	// While down, idResume starts running; host does NOT resend FrameQuotaReset.
	coretest.Patch(a.eng, idResume, func(th *core.Thread, now time.Time) []core.Event {
		th.Running, th.RunStartedAt, th.ActivityAt = true, &now, now
		return nil
	})

	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f2.URL, 1)
	if pendingFor(t, kv, pendingQuota, idWait) == nil {
		t.Fatal("f2 dropped the reset of the waiting thread")
	}
	if p := pendingFor(t, kv, pendingQuota, idResume); p != nil {
		t.Fatalf("f2 kept the reset of the resumed thread: %+v", p)
	}
	f2.stop()

	setDue(t, kv, idWait, time.Now().Add(-time.Second))
	p3 := &fakePush{}
	f3 := startFront(t, Options{Push: p3, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	eventually(t, "quota reset push from f3 for waiting thread after restart", func() bool {
		for _, pl := range p3.payloads() {
			if pl.ThreadID == idWait && pl.State == "quota" {
				return pl.Body == "Quota reset · The 5 h window reset; this thread still waits"
			}
		}
		return false
	})
	delivered(t, kv)
	f3.stop()

	p4 := &fakePush{}
	f4 := startFront(t, Options{Push: p4, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f4.URL, 1)
	delivered(t, kv)
	for i, want := range []int{0, 0, 1, 0} {
		p := []*fakePush{p1, p2, p3, p4}[i]
		if n := countPushes(p, idWait, "quota"); n != want {
			t.Fatalf("f%d sent %d quota pushes for the waiting thread, want %d", i+1, n, want)
		}
		if n := countPushes(p, idResume, "quota"); n != 0 {
			t.Fatalf("f%d sent %d quota pushes for the resumed thread", i+1, n)
		}
	}
}

// V0.persist-delayed-pushes, V0.persist-runtime-state: pending pushes older
// than pendingPushKeep are dropped on load and never fire on reconnect, while
// unexpired entries in the same store still fire.
func TestExpiredPendingPushDroppedOnLoad(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	kv := &memKV{}
	host := HostConfig{Name: "a", URL: a.hs.URL}

	// Create two done threads on the host first.
	p0 := &fakePush{}
	f0 := startFront(t, Options{Push: p0, NotifyDelay: outOfReach}, host)
	online(t, f0.URL, 1)
	idOld := create(t, f0.URL, "a", "expired-thread")
	idFresh := create(t, f0.URL, "a", "fresh-thread")
	for _, id := range []string{idOld, idFresh} {
		coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
			th.Running, th.Starting, th.ActivityAt = false, nil, now
			return nil
		})
	}
	eventually(t, "threads done", func() bool {
		return f0.frontAttention(idOld) == "done" && f0.frontAttention(idFresh) == "done"
	})
	f0.stop()

	// The fresh one comes due last: its push says the other had its chance.
	now := time.Now()
	seed, err := json.Marshal([]pendingPush{
		{Kind: pendingAttention, Host: "a", Thread: idOld, State: "done", Due: now.Add(-pendingPushKeep - time.Minute)},
		{Kind: pendingAttention, Host: "a", Thread: idFresh, State: "done", Due: now.Add(200 * time.Millisecond)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := kv.SetKV(pendingPushesKey, string(seed)); err != nil {
		t.Fatal(err)
	}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, NotifyDelay: outOfReach}, host)
	online(t, f1.URL, 1)
	eventually(t, "fresh pending push fires", func() bool { return countPushes(p1, idFresh, "done") == 1 })
	delivered(t, kv)
	if n := countPushes(p1, idOld, "done"); n != 0 {
		t.Fatalf("expired pending push fired: %d", n)
	}
}

// V0.persist-delayed-pushes: a re-armed done push is suppressed if a device
// beats presence for that thread after the restart and before the deadline.
func TestDelayedDonePushSuppressedWhenWatchedAfterRestart(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	kv := &memKV{}
	cacheDir := t.TempDir()
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	online(t, f1.URL, 1)
	id := create(t, f1.URL, "a", "watched-after-restart")
	idOther := create(t, f1.URL, "a", "not-watched")
	for _, id := range []string{id, idOther} {
		coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
			th.Running, th.Starting, th.ActivityAt = false, nil, now
			return nil
		})
		eventually(t, "done push stored by f1", func() bool { return pendingFor(t, kv, pendingAttention, id) != nil })
	}
	f1.stop()

	// The host is away while f2 starts. A front sends nothing for a host it
	// has not heard from, so the beat comes before the deadline is acted on.
	a.setDown(true)
	now := time.Now()
	setDue(t, kv, id, now.Add(-time.Second))
	setDue(t, kv, idOther, now.Add(200*time.Millisecond))
	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: outOfReach}, host)
	code, _ := post(t, f2.URL+"/api/front/presence", `{"host":"`+testID("a")+`","threadId":"`+id+`","device":"phone"}`)
	if code != 204 {
		t.Fatalf("presence beat status %d", code)
	}
	if pendingFor(t, kv, pendingAttention, id) == nil {
		t.Fatal("f2 acted on the push before it heard from the host")
	}
	a.setDown(false)

	// The unwatched thread comes due last: its push says the other had its chance.
	eventually(t, "done push for the unwatched thread", func() bool { return countPushes(p2, idOther, "done") == 1 })
	delivered(t, kv)
	if n := countPushes(p1, id, "done") + countPushes(p2, id, "done"); n != 0 {
		t.Fatalf("pushed done for thread watched after restart: %d", n)
	}
}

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

func frontTitle(r *runningFront, id string) string {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	for _, l := range r.f.all() {
		if m := l.raw[id].m(); m != nil {
			s, _ := m["title"].(string)
			return s
		}
	}
	return ""
}

// V0.persist-delayed-pushes, V0.persist-runtime-state: a delayed done push
// survives a front restart within NotifyDelay, still waits out its delay, and
// does not double-push on a later restart after it already fired.
func TestDelayedDonePushSurvivesRestart(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	kv := &memKV{}
	cacheDir := t.TempDir()
	const wait = 1500 * time.Millisecond
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f1.URL, 1)
	id := create(t, f1.URL, "a", "done-restart")
	ask(a, id, "Which colour?")
	eventually(t, "asking on f1", func() bool { return f1.frontAttention(id) == "asking" })

	started := time.Now()
	coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
		th.Decisions, th.Running, th.Starting, th.ActivityAt = nil, false, nil, now
		return nil
	})
	eventually(t, "done on f1", func() bool { return f1.frontAttention(id) == "done" })
	f1.stop()

	if time.Since(started) > wait/2 {
		t.Skip("machine too slow for restart within NotifyDelay")
	}
	if n := countPushes(p1, id, "done"); n != 0 {
		t.Fatalf("f1 pushed before NotifyDelay: %d", n)
	}

	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f2.URL, 1)
	if time.Since(started) < wait-200*time.Millisecond {
		if n := countPushes(p2, id, "done"); n != 0 {
			t.Fatalf("f2 pushed before remaining NotifyDelay elapsed: %d", n)
		}
	}
	eventually(t, "done push from f2 after restart", func() bool { return countPushes(p2, id, "done") == 1 })
	time.Sleep(300 * time.Millisecond)
	if n := countPushes(p1, id, "done"); n != 0 {
		t.Fatalf("stopped f1 still pushed: %d", n)
	}
	if n := countPushes(p2, id, "done"); n != 1 {
		t.Fatalf("want 1 done push from f2, got %d", n)
	}
	f2.stop()

	// A second restart after delivery must not double-push.
	p3 := &fakePush{}
	f3 := startFront(t, Options{Push: p3, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f3.URL, 1)
	time.Sleep(200 * time.Millisecond)
	if n := countPushes(p3, id, "done"); n != 0 {
		t.Fatalf("double-pushed after restart: %d", n)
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
	const wait = 100 * time.Millisecond
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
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

	time.Sleep(wait + 80*time.Millisecond)
	if n := countPushes(p1, id, "blocked"); n != 0 {
		t.Fatalf("stopped f1 pushed: %d", n)
	}

	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f2.URL, 1)
	eventually(t, "overdue blocked push from f2 after reconnect", func() bool { return countPushes(p2, id, "blocked") == 1 })
	time.Sleep(150 * time.Millisecond)
	if n := countPushes(p2, id, "blocked"); n != 1 {
		t.Fatalf("want 1 blocked push from f2, got %d", n)
	}
	f2.stop()

	p3 := &fakePush{}
	f3 := startFront(t, Options{Push: p3, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f3.URL, 1)
	time.Sleep(150 * time.Millisecond)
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
	const wait = 1500 * time.Millisecond
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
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
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f2.URL, 1)
	// After restart, before the deadline: owner sees the third thread.
	if raw, _ := kv.GetKV(pendingPushesKey); raw == "" {
		t.Skip("machine too slow: pending push already fired before markSeen")
	}
	if _, err := a.eng.Apply(core.Input{Source: core.FromOwner, Kind: "thread.markSeen", Thread: idSeenAfter}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "seen-after synced on f2", func() bool { return f2.frontAttention(idSeenAfter) == "seen" })
	eventually(t, "pending pushes KV cleared", func() bool {
		raw, _ := kv.GetKV(pendingPushesKey)
		return raw == ""
	})
	time.Sleep(200 * time.Millisecond)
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
	const wait = 250 * time.Millisecond
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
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
	// Barrier frame on the same ordered SSE stream so f1 has handled both quota
	// reset frames before we stop it.
	coretest.Patch(a.eng, idWait, func(th *core.Thread, now time.Time) []core.Event {
		th.Title = "quota-wait-after-reset"
		return nil
	})
	eventually(t, "barrier frame received on f1", func() bool {
		return frontTitle(f1, idWait) == "quota-wait-after-reset"
	})
	f1.stop()

	// While down, idResume starts running; host does NOT resend FrameQuotaReset.
	coretest.Patch(a.eng, idResume, func(th *core.Thread, now time.Time) []core.Event {
		th.Running, th.RunStartedAt, th.ActivityAt = true, &now, now
		return nil
	})

	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f2.URL, 1)
	eventually(t, "quota reset push from f2 for waiting thread after restart", func() bool {
		for _, pl := range p2.payloads() {
			if pl.ThreadID == idWait && pl.State == "quota" {
				return pl.Body == "Quota reset · The 5 h window reset; this thread still waits"
			}
		}
		return false
	})
	time.Sleep(wait + 100*time.Millisecond)
	if n := countPushes(p1, idWait, "quota"); n != 0 {
		t.Fatalf("stopped f1 pushed quota reset: %d", n)
	}
	if n := countPushes(p2, idWait, "quota"); n != 1 {
		t.Fatalf("want 1 quota push from f2 for waiting thread, got %d", n)
	}
	if n := countPushes(p2, idResume, "quota"); n != 0 {
		t.Fatalf("pushed quota reset for resumed thread: %d", n)
	}
	f2.stop()

	p3 := &fakePush{}
	f3 := startFront(t, Options{Push: p3, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f3.URL, 1)
	time.Sleep(150 * time.Millisecond)
	if n := countPushes(p3, idWait, "quota"); n != 0 {
		t.Fatalf("double-pushed quota reset after restart: %d", n)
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
	f0 := startFront(t, Options{Push: p0, NotifyDelay: time.Hour}, host)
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

	now := time.Now()
	seed, err := json.Marshal([]pendingPush{
		{Kind: pendingAttention, Host: "a", Thread: idOld, State: "done", Due: now.Add(-pendingPushKeep - time.Minute)},
		{Kind: pendingAttention, Host: "a", Thread: idFresh, State: "done", Due: now.Add(-time.Second)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := kv.SetKV(pendingPushesKey, string(seed)); err != nil {
		t.Fatal(err)
	}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, NotifyDelay: 50 * time.Millisecond}, host)
	online(t, f1.URL, 1)
	eventually(t, "fresh pending push fires", func() bool { return countPushes(p1, idFresh, "done") == 1 })
	time.Sleep(150 * time.Millisecond)
	if n := countPushes(p1, idOld, "done"); n != 0 {
		t.Fatalf("expired pending push fired: %d", n)
	}
	raw, _ := kv.GetKV(pendingPushesKey)
	if raw != "" {
		t.Fatalf("expected pending pushes KV empty after delivery, got %q", raw)
	}
}

// V0.persist-delayed-pushes: a re-armed done push is suppressed if a device
// beats presence for that thread after the restart and before the deadline.
func TestDelayedDonePushSuppressedWhenWatchedAfterRestart(t *testing.T) {
	t.Parallel()
	a := fullHost(t, "a", "pa")
	kv := &memKV{}
	cacheDir := t.TempDir()
	const wait = 1500 * time.Millisecond
	host := HostConfig{Name: "a", URL: a.hs.URL}

	p1 := &fakePush{}
	f1 := startFront(t, Options{Push: p1, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f1.URL, 1)
	id := create(t, f1.URL, "a", "watched-after-restart")
	ask(a, id, "Check?")
	eventually(t, "asking on f1", func() bool { return f1.frontAttention(id) == "asking" })

	coretest.Patch(a.eng, id, func(th *core.Thread, now time.Time) []core.Event {
		th.Decisions, th.Running, th.Starting, th.ActivityAt = nil, false, nil, now
		return nil
	})
	eventually(t, "done on f1", func() bool { return f1.frontAttention(id) == "done" })
	f1.stop()

	p2 := &fakePush{}
	f2 := startFront(t, Options{Push: p2, Store: kv, CacheDir: cacheDir, NotifyDelay: wait}, host)
	online(t, f2.URL, 1)
	code, _ := post(t, f2.URL+"/api/front/presence", `{"host":"`+testID("a")+`","threadId":"`+id+`","device":"phone"}`)
	if code != 204 {
		t.Fatalf("presence beat status %d", code)
	}
	if raw, _ := kv.GetKV(pendingPushesKey); raw == "" {
		t.Skip("machine too slow: pending push already fired before presence beat")
	}
	eventually(t, "pending push consumed after deadline", func() bool {
		raw, _ := kv.GetKV(pendingPushesKey)
		return raw == ""
	})
	time.Sleep(150 * time.Millisecond)
	if n := countPushes(p1, id, "done") + countPushes(p2, id, "done"); n != 0 {
		t.Fatalf("pushed done for thread watched after restart: %d", n)
	}
}

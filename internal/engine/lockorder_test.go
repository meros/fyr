// SPEC 0.5 V0.147: the engine, the slot pool, the job tracker and the load
// sampler, wired as fyrd wires them, never wait on each other in a cycle.
// fyrd hung on 17 Nov: the engine's tick held e.mu and asked the tracker
// (Jobs.mu) when a slot was last active, while the sampler's tick held
// Jobs.mu and asked the engine (e.mu) for an ended hold's project.
package engine

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/jobs"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/guard/resource"

	"github.com/meros/fyr/internal/hostload"
	"github.com/meros/fyr/internal/lockwatch"
	"github.com/meros/fyr/internal/slots"
)

// noHang fails the test with every goroutine's stack when f does not
// return within d.
func noHang(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(d):
		buf := make([]byte, 1<<20)
		n := runtime.Stack(buf, true)
		t.Fatalf("hung for %s:\n%s", d, buf[:n])
	}
}

func TestV147LoadSlotsAndTicksDoNotDeadlock(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	pool := slots.New(1)
	e.UseSlots(pool)
	jobs := &jobs.Jobs{Project: e.ThreadProject}
	e.SlotActive = jobs.Active
	guardDeps(t, e)
	proc := t.TempDir()
	if err := os.WriteFile(filepath.Join(proc, "loadavg"), []byte("1.00 1.00 1.00 1/1 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sampler := &hostload.Sampler{Proc: proc, Cores: 4, Slots: pool, Jobs: jobs}
	pool.Cost = func(h resource.Holder) resource.Need {
		if _, ok := jobs.Active(h.Owner); ok {
			return resource.Need{CPU: 1}
		}
		return resource.Need{CPU: 1}
	}
	pool.Admit = func(head resource.Holder, held []resource.Holder) (bool, string, string) {
		_ = sampler.Signals()
		return len(held) < 1, "", ""
	}
	a, b := bareThread(t, e), bareThread(t, e)
	running(e, a) // a running holder: sweepSlots asks SlotActive under e.mu
	running(e, b)
	pool.Acquire(a, resource.Test)

	noHang(t, 10*time.Second, func() {
		stop := time.Now().Add(1500 * time.Millisecond)
		var wg sync.WaitGroup
		loop := func(f func()) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for time.Now().Before(stop) {
					f()
				}
			}()
		}
		loop(e.Tick)
		loop(sampler.Tick)
		loop(func() { _ = sampler.Get() }) // GET /api/load
		loop(func() { _, _ = e.Thread(a) })
		loop(func() {
			// b's holds end between two sampler ticks: Jobs records them
			// and asks the engine for b's project.
			pool.Release(a)
			pool.Acquire(b, resource.Test)
			pool.Release(b)
			pool.Acquire(a, resource.Test)
		})
		wg.Wait()
	})
}

// The owner hears of a stall while e.mu is the stuck lock.
func TestV147StallIsToldWhileTheEngineIsStuck(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	sub := e.Hub.Subscribe()
	defer e.Hub.Unsubscribe(sub)
	s := lockwatch.Stall{At: time.Now().UTC(), What: "lock engine.mu held 11s", File: "/d/stalls/x.txt"}
	e.mu.Lock()
	noHang(t, 2*time.Second, func() { e.SetStall(s) })
	e.mu.Unlock()
	got, _ := e.StallState(time.Now()).(lockwatch.Stall)
	if got.File != s.File {
		t.Fatalf("%+v", got)
	}
	if e.StallState(time.Now().Add(25*time.Hour)) != nil {
		t.Fatal("a day-old stall still shows")
	}
	select {
	case f := <-sub:
		if f.Event != "stall" {
			t.Fatalf("%+v", f)
		}
	case <-time.After(time.Second):
		t.Fatal("no stall frame")
	}
}

// SPEC 0.5 V0.182: the hooks no other test reaches are called without e.mu
// too: the owner's heavy-job and update commands and the gate's refusal count.
func TestV182DepsAreCalledWithoutTheEngineLock(t *testing.T) {
	t.Parallel()
	e, _, now, a := undEngine(t)
	var calls []string
	e.HeavyRemove = func(p string) bool { calls = append(calls, "remove "+p); return true }
	e.UndeclaredSettings = func(map[string]any) error { calls = append(calls, "settings"); return nil }
	e.ServicePatterns = func(add, remove string) error { calls = append(calls, "service +"+add+" -"+remove); return nil } // V0.services-not-jobs
	e.UpdateNow = func() error { calls = append(calls, "update"); return nil }
	e.SetupFix = func(action string, _ map[string]any) (any, error) {
		calls = append(calls, "setup "+action)
		return map[string]any{"ok": true}, nil
	}
	e.HeavyRefused = func(class string) { calls = append(calls, "refused "+class) }
	e.Undeclared = func() []resource.Undeclared { return []resource.Undeclared{flagFor(a, *now)} }
	guardDeps(t, e)
	for i, c := range []api.Cmd{
		{Action: hostkinds.KindHeavyRemove, Args: map[string]any{"pattern": "make check"}},
		{Action: hostkinds.KindUndeclaredSettings, Args: map[string]any{"on": false}},
		{Action: hostkinds.KindServicePatterns, Args: map[string]any{"add": "rails server"}},
		{Action: hostkinds.KindUpdateNow},
		{Action: hostkinds.KindHostSetupFix, Args: map[string]any{"action": "clt"}},
	} {
		c.CommandID = "c" + string(rune('0'+i))
		if r := e.Command(c); !r.OK {
			t.Fatalf("%s: %+v", c.Action, r)
		}
	}
	e.Slots.Acquire("t_other1", resource.Test)
	e.Slots.Acquire("t_other2", resource.Test)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make check", ToolUse: "tu"})
	e.Tick()
	want := []string{"remove make check", "settings", "service +rails server -", "update", "setup clt", "refused make check"}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls %v, want %v", calls, want)
	}
}

// V0.guard-component: the guard's locks (guardMu, the engine's mu, heavyMu,
// the pool's) nest only in the order guard.go states. Every entry point of
// the guard runs at once beside the engine's tick, the owner's commands and
// a subagent's end; a pair taken in the wrong order hangs here.
func TestGuardLocksDoNotDeadlock(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	c := bareThread(t, e)
	running(e, c)
	var free atomic.Pointer[float64]
	half, short := 0.5, 0.04
	free.Store(&half)
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotSignals = func() resource.Signals {
		f := free.Load()
		return resource.Signals{Provider: "cgroups", Headroom: f, Stall: shortStall(*f), CPU: 8, Memory: 16 << 30}
	}
	e.HeavySoft = func(class string) bool { return class == "gradle assemble" }
	e.SlotFreeze = func(string) bool { return true }
	e.SlotThaw = func(string) {}
	e.SlotGrowth = func(string) uint64 { return 1 << 30 }
	e.SubagentLive = func(string, string) bool { return true }
	guardDeps(t, e)

	noHang(t, 20*time.Second, func() {
		stop := time.Now().Add(1500 * time.Millisecond)
		var wg sync.WaitGroup
		loop := func(f func(i int)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; time.Now().Before(stop); i++ {
					f(i)
				}
			}()
		}
		loop(func(int) { e.Tick() })
		loop(func(int) { e.GuardNow() })
		for _, th := range []string{a, b, c} {
			loop(func(i int) {
				tu := th + "-" + strconv.Itoa(i)
				e.HeavyGate(HeavyCall{Thread: th, Class: "go test ./...", ToolUse: tu})
				e.HeavyDone(th, tu)
			})
		}
		loop(func(i int) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
			defer cancel()
			tu := "held-" + strconv.Itoa(i)
			e.HeavyAdmit(ctx, HeavyCall{Thread: c, Class: "make test", ToolUse: tu, Subagent: i%2 == 0, Agent: "sub"})
			e.HeavyDone(c, tu)
		})
		loop(func(int) { _ = e.HeavyQueue(); _ = e.GuardView(); _ = e.HeldCall(a) })
		loop(func(int) { e.SubagentEnded(c, "sub"); _ = e.SubagentNote(c, "sub") })
		loop(func(i int) {
			if i%2 == 0 {
				_ = e.HeavyFront(b)
			} else {
				_ = e.HeavyCancel(b)
			}
		})
		loop(func(i int) {
			free.Store([]*float64{&half, &short}[i%2])
			_, _ = e.Thread(a)
		})
		wg.Wait()
	})
}

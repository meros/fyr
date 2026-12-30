package engine

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/store"
)

func TestSubmitAutoFallbackProviderPolicyGuard(t *testing.T) {
	st, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := New(st)
	defer e.Close()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	e.SetNow(func() time.Time { return now })
	e.ProfileExists = func(id string) bool { return id == "claude-a" || id == "claude-b" }

	dir := t.TempDir()
	// Create project, then configure strict provider policy allowing only claude-a.
	pr := e.submit(core.Input{
		Source: core.FromOwner,
		Kind:   core.KindProjectCreate,
		CmdID:  "p1",
		Args:   core.Args{"name": "Acme", "folder": dir},
	})
	if !pr.OK {
		t.Fatalf("create project: %+v", pr)
	}
	pid := pr.Result.(map[string]any)["id"].(string)
	if r := e.submit(core.Input{
		Source: core.FromOwner,
		Kind:   core.KindProjectUpdate,
		CmdID:  "p1_pol",
		Args: core.Args{
			"id": pid,
			"providers": map[string]any{
				"primary": []map[string]any{{"profile": "claude-a"}},
				"strict":  true,
			},
		},
	}); !r.OK {
		t.Fatalf("set strict policy: %+v", r)
	}

	cr := e.submit(core.Input{
		Source: core.FromOwner,
		Kind:   "thread.create",
		CmdID:  "t1",
		Args:   core.Args{"cwd": dir, "projectId": pid, "profile": "claude-a", "text": "hello"},
	})
	if !cr.OK {
		t.Fatalf("create thread: %+v", cr)
	}
	tid := cr.ThreadID

	// Put thread in quota-stopped state so KindAutoFallback is eligible.
	if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunStarted, Thread: tid}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Apply(core.Input{
		Source: core.Observer(core.ObsProcess),
		Kind:   core.KindRunEnded,
		Thread: tid,
		Args:   core.RunEndedArgs{Failure: &core.Failure{Class: core.ClassQuota, Message: "quota"}, Data: map[string]any{}},
	}); err != nil {
		t.Fatal(err)
	}

	// Disallowed profile via typed AutoFallbackArgs must be rejected with 403.
	disallowed := e.submit(core.Input{
		Source: core.Observer(core.ObsQuota),
		Kind:   core.KindAutoFallback,
		Thread: tid,
		Args: core.AutoFallbackArgs{
			Profile:       "claude-b",
			SourceAccount: "acct-a",
			TargetAccount: "acct-b",
			Reason:        "quota",
		},
	})
	if disallowed.OK || disallowed.Status != 403 {
		t.Fatalf("disallowed AutoFallback reply = %+v, want Status 403", disallowed)
	}

	// Non-existent profile via typed AutoFallbackArgs must be rejected with 400.
	missing := e.submit(core.Input{
		Source: core.Observer(core.ObsQuota),
		Kind:   core.KindAutoFallback,
		Thread: tid,
		Args: core.AutoFallbackArgs{
			Profile:       "ghost",
			SourceAccount: "acct-a",
			TargetAccount: "acct-g",
			Reason:        "quota",
		},
	})
	if missing.OK || missing.Status != 400 {
		t.Fatalf("missing profile AutoFallback reply = %+v, want Status 400", missing)
	}

	// Relax policy to allow claude-b and verify typed AutoFallbackArgs survives submit untouched.
	upd := e.submit(core.Input{
		Source: core.FromOwner,
		Kind:   core.KindProjectUpdate,
		CmdID:  "p2",
		Args: core.Args{
			"id": pid,
			"providers": map[string]any{
				"primary":  []any{map[string]any{"profile": "claude-a"}},
				"fallback": []any{map[string]any{"profile": "claude-b"}},
				"strict":   true,
			},
		},
	})
	if !upd.OK {
		t.Fatalf("update project: %+v", upd)
	}
	allowed := e.submit(core.Input{
		Source: core.Observer(core.ObsQuota),
		Kind:   core.KindAutoFallback,
		Thread: tid,
		Args: core.AutoFallbackArgs{
			Profile:       "claude-b",
			SourceAccount: "acct-a",
			TargetAccount: "acct-b",
			Reason:        "quota",
		},
	})
	if !allowed.OK {
		t.Fatalf("allowed AutoFallback failed (args clobbered?): %+v", allowed)
	}
}

func TestReplayCorruptReceiptReturns500(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fyr.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write(func(tx *store.Tx) error {
		return tx.PutReceipt("c_corrupt", "placeholder", time.Now())
	}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	// Corrupt the stored receipt JSON directly in SQLite.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE receipts SET result='{not valid json' WHERE id='c_corrupt'`); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	raw.Close()

	st, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := New(st)
	defer e.Close()

	r, done := e.replay("c_corrupt")
	if !done || r.Status != 500 || r.Error == "" {
		t.Fatalf("replay(c_corrupt) = (%+v, %t), want (Status:500 with error, true)", r, done)
	}
}

func TestInvMapsPrunedOnArchiveColdAndDelete(t *testing.T) {
	st, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := New(st)
	defer e.Close()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	e.SetNow(func() time.Time { return now })
	e.ColdAfter = time.Minute

	makeThread := func(cmd string) string {
		r := e.submit(core.Input{
			Source: core.FromOwner,
			Kind:   "thread.create",
			CmdID:  cmd,
			Args:   core.Args{"cwd": t.TempDir(), "text": "hi"},
		})
		if !r.OK {
			t.Fatalf("create %s: %+v", cmd, r)
		}
		return r.ThreadID
	}
	tArch := makeThread("c_arch")
	tCold := makeThread("c_cold")
	tDel := makeThread("c_del")
	tLive := makeThread("c_live")

	// Seed per-thread invariant maps for all 4 threads.
	e.inv.mu.Lock()
	e.inv.threadRing = map[string][]string{}
	e.inv.lastSend = map[string]sendRecord{}
	e.inv.failRuns = map[string][]time.Time{}
	e.inv.wakeStart = map[string]time.Time{}
	e.inv.wakeRuns = map[string][]time.Time{}
	e.inv.summaryInRun = map[string]bool{}
	for _, id := range []string{tArch, tCold, tDel, tLive} {
		e.inv.threadRing[id] = []string{"line"}
		e.inv.lastSend[id] = sendRecord{text: "hi", at: now}
		e.inv.failRuns[id] = []time.Time{now}
		e.inv.wakeStart[id] = now
		e.inv.wakeRuns[id] = []time.Time{now}
		e.inv.summaryInRun[id] = true
	}
	e.inv.mu.Unlock()

	// 1. Archive tArch.
	if r := e.submit(core.Input{Source: core.FromOwner, Kind: "thread.archive", Thread: tArch, CmdID: "arch1"}); !r.OK {
		t.Fatalf("archive: %+v", r)
	}
	// 2. Settle tCold and advance clock past ColdAfter so coldPass freezes it.
	if r := e.submit(core.Input{Source: core.FromOwner, Kind: "thread.settle", Thread: tCold, CmdID: "settle1"}); !r.OK {
		t.Fatalf("settle: %+v", r)
	}
	now = now.Add(2 * time.Hour)
	e.coldPass()
	// 3. Delete tDel via rollbackHandIn.
	e.rollbackHandIn(tDel)

	e.inv.mu.Lock()
	defer e.inv.mu.Unlock()
	for _, gone := range []string{tArch, tCold, tDel} {
		if _, ok := e.inv.threadRing[gone]; ok {
			t.Fatalf("threadRing still holds %s", gone)
		}
		if _, ok := e.inv.lastSend[gone]; ok {
			t.Fatalf("lastSend still holds %s", gone)
		}
		if _, ok := e.inv.failRuns[gone]; ok {
			t.Fatalf("failRuns still holds %s", gone)
		}
		if _, ok := e.inv.wakeStart[gone]; ok {
			t.Fatalf("wakeStart still holds %s", gone)
		}
		if _, ok := e.inv.wakeRuns[gone]; ok {
			t.Fatalf("wakeRuns still holds %s", gone)
		}
		if _, ok := e.inv.summaryInRun[gone]; ok {
			t.Fatalf("summaryInRun still holds %s", gone)
		}
	}
	if _, ok := e.inv.threadRing[tLive]; !ok {
		t.Fatalf("live thread %s was erroneously pruned from threadRing", tLive)
	}
}

func TestEngineCloseWaitsAndCancelsBG(t *testing.T) {
	st, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := New(st)

	var sweepDone atomic.Bool
	started := make(chan struct{})
	release := make(chan struct{})
	e.LeftoverSweep = func() {
		close(started)
		<-release
		sweepDone.Store(true)
	}

	titleStarted := make(chan struct{})
	var titleCancelled atomic.Bool
	e.Titler = func(ctx context.Context, _ string, _ string) (string, error) {
		close(titleStarted)
		<-ctx.Done()
		titleCancelled.Store(true)
		return "", ctx.Err()
	}

	// Create a thread and append a user event so makeTitle reaches Titler.
	r := e.submit(core.Input{
		Source: core.FromOwner,
		Kind:   "thread.create",
		CmdID:  "c_close",
		Args:   core.Args{"cwd": t.TempDir(), "text": "hello world"},
	})
	if !r.OK {
		t.Fatalf("create: %+v", r)
	}
	if _, err := st.Write(func(tx *store.Tx) error {
		return tx.Append(r.ThreadID, "user", map[string]any{"text": "hello world"}, time.Now())
	}); err != nil {
		t.Fatal(err)
	}

	if !e.goBG(e.LeftoverSweep) {
		t.Fatal("expected goBG to accept LeftoverSweep")
	}
	if !e.goBG(func() { e.autoTitle(r.ThreadID, core.TitleAutoStart) }) {
		t.Fatal("expected goBG to accept autoTitle")
	}
	<-started
	<-titleStarted

	closed := make(chan struct{})
	go func() {
		e.Close()
		close(closed)
	}()

	// Close must wait for LeftoverSweep to finish.
	select {
	case <-closed:
		t.Fatal("Close returned before tracked goroutine finished")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)

	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after goroutines exited")
	}
	if !sweepDone.Load() {
		t.Fatal("LeftoverSweep did not finish before Close returned")
	}
	if !titleCancelled.Load() {
		t.Fatal("Titler context was not cancelled by Close")
	}
	if e.goBG(func() {}) {
		t.Fatal("goBG should refuse new goroutines after Close")
	}
	// Second Close is a safe no-op.
	e.Close()
}

func TestGuardTickSerializedConcurrent(t *testing.T) {
	st, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := New(st)
	defer e.Close()

	var inFlight atomic.Int32
	var maxConcurrent atomic.Int32
	mech(e).sample = func() resource.Signals {
		n := inFlight.Add(1)
		for {
			cur := maxConcurrent.Load()
			if n <= cur || maxConcurrent.CompareAndSwap(cur, n) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		inFlight.Add(-1)
		return resource.Signals{Provider: "test"}
	}
	mech(e).freeze = func(string) bool { return false }
	mech(e).thaw = func(string) {}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				e.guardTick(resource.Snapshot{})
			}
		}()
	}
	wg.Wait()
	if got := maxConcurrent.Load(); got != 1 {
		t.Fatalf("guardTick ran concurrently: max in-flight = %d, want 1", got)
	}
}

func TestTitleEventsBounded(t *testing.T) {
	st, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := New(st)
	defer e.Close()

	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	const total = 1500
	if _, err := st.Write(func(tx *store.Tx) error {
		for i := range total {
			if err := tx.Append("t_big", "user", map[string]any{"text": fmt.Sprintf("msg %d", i)}, now.Add(time.Duration(i)*time.Second)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	evs, err := e.titleEvents("t_big")
	if err != nil {
		t.Fatal(err)
	}
	wantLen := titleHeadEvents + titleTailEvents
	if len(evs) != wantLen {
		t.Fatalf("titleEvents len = %d, want %d", len(evs), wantLen)
	}
	if evs[0].Seq != 1 || evs[len(evs)-1].Seq != total {
		t.Fatalf("titleEvents bounds = [%d..%d], want [1..%d]", evs[0].Seq, evs[len(evs)-1].Seq, total)
	}
	for i := 1; i < len(evs); i++ {
		if evs[i].Seq <= evs[i-1].Seq {
			t.Fatalf("non-increasing seq at %d: %d <= %d", i, evs[i].Seq, evs[i-1].Seq)
		}
	}
}

func TestPrewarmColdThreadsInProjectAndRecord(t *testing.T) {
	st, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := New(st)
	defer e.Close()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	e.SetNow(func() time.Time { return now })
	e.ColdAfter = time.Minute

	dir := t.TempDir()
	pr := e.submit(core.Input{
		Source: core.FromOwner,
		Kind:   core.KindProjectCreate,
		CmdID:  "p_prewarm",
		Args:   core.Args{"name": "Acme", "folder": dir},
	})
	if !pr.OK {
		t.Fatalf("create project: %+v", pr)
	}
	pid := pr.Result.(map[string]any)["id"].(string)

	cr := e.submit(core.Input{
		Source: core.FromOwner,
		Kind:   "thread.create",
		CmdID:  "t_prewarm",
		Args:   core.Args{"cwd": dir, "projectId": pid, "text": "hello"},
	})
	if !cr.OK {
		t.Fatalf("create thread: %+v", cr)
	}
	tid := cr.ThreadID

	// Observe a branch so the thread references a host change record.
	if _, err := e.Apply(core.Input{
		Source: core.Observer(core.ObsGit),
		Kind:   core.KindGitObserved,
		Thread: tid,
		Args:   core.GitFacts{Path: dir, Repo: "example.com/acme/app", Branch: "feat/x", Base: "main", Head: "aaa111", Ahead: 1},
	}); err != nil {
		t.Fatal(err)
	}
	// Settle thread and freeze it cold.
	if r := e.submit(core.Input{Source: core.FromOwner, Kind: "thread.settle", Thread: tid, CmdID: "s_prewarm"}); !r.OK {
		t.Fatalf("settle: %+v", r)
	}
	now = now.Add(2 * time.Hour)
	e.coldPass()
	e.mu.Lock()
	if e.cold[tid] == nil {
		e.mu.Unlock()
		t.Fatalf("expected thread %s to be cold", tid)
	}
	e.mu.Unlock()

	// Updating the referenced record should prewarm and thaw the cold thread.
	if _, err := e.Apply(core.Input{
		Source: core.Observer(core.ObsGit),
		Kind:   core.KindGitObserved,
		Thread: tid,
		Args:   core.GitFacts{Path: dir, Repo: "example.com/acme/app", Branch: "feat/x", Base: "main", Head: "bbb222", Ahead: 2},
	}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	if e.cold[tid] != nil || e.threads[tid] == nil {
		e.mu.Unlock()
		t.Fatalf("expected thread %s to be thawed after applyRecord", tid)
	}
	e.mu.Unlock()

	// Freeze cold again and archive the project: applyProject should prewarm and shelve it cleanly.
	now = now.Add(2 * time.Hour)
	e.coldPass()
	e.mu.Lock()
	if e.cold[tid] == nil {
		e.mu.Unlock()
		t.Fatalf("expected thread %s to go cold again", tid)
	}
	e.mu.Unlock()

	arch := e.submit(core.Input{
		Source: core.FromOwner,
		Kind:   core.KindProjectArchive,
		CmdID:  "pa_prewarm",
		Args:   core.Args{"id": pid},
	})
	if !arch.OK {
		t.Fatalf("archive project: %+v", arch)
	}
	th, ok := e.Thread(tid)
	if !ok || th.ShelvedAt == nil {
		t.Fatalf("expected thread %s to be shelved after project archive, got ok=%t shelved=%v", tid, ok, th.ShelvedAt)
	}
}

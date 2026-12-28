package engine

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

// the owner opts a repo in to auto-merge; then an agent's merge
// ask merges with no press once its head is green, and the setting outlives
// a restart. A repo not in the setting waits for the owner as before.
func TestAutoMergeByRepoSetting(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	h := newHarness(t, time.Minute)
	id := h.create("x")
	h.wait(id, "done", state(core.Done))
	url := "https://github.com/acme/app/pull/9"
	observe := func(checks core.Checks) {
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{URL: url, Repo: "acme/app", Number: 9, State: "OPEN", Checks: checks, Head: head, MergeState: "CLEAN"}, now)
			return nil
		})
	}
	observe(core.ChecksPending)
	c := changeOf(h, id, "pr:acme/app#9")
	if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "reason": "green soon", "after": "follow up"}); isErr {
		t.Fatalf("change_request: %s", out)
	}
	if got := h.e.AutoMergeRepos(); len(got) != 1 || got[0].Repo != "acme/app" || got[0].On {
		t.Fatalf("repos %+v", got)
	}
	// The setting is off: green checks leave the ask for the owner.
	observe(core.ChecksPass)
	time.Sleep(100 * time.Millisecond)
	if th, _ := h.e.Thread(id); len(th.Decisions) != 1 || h.r.n() != 0 {
		t.Fatalf("merged without the setting: %d decisions, %d runs", len(th.Decisions), h.r.n())
	}
	for _, d := range h.e.Snapshot() {
		if d.ID == id && d.PushQuiet {
			t.Fatal("an ask the owner must answer is quiet")
		}
	}
	// The owner opts the repo in: the waiting ask merges at once.
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": "Acme/App", "on": true}); !r.OK {
		t.Fatalf("set: %+v", r)
	}
	eventually(t, "the auto-approved merge ran", func() bool { return h.r.n() == 1 })
	h.r.mu.Lock()
	call := h.r.calls[0]
	h.r.mu.Unlock()
	if call.Action != core.FyrMerge || call.Args["head"] != head || call.Args["auto"] != "acme/app" {
		t.Fatalf("ran %+v", call)
	}
	eventually(t, "the thread says it", func() bool { return hasEvent(h.events(id), "effect.result", "Auto-approved") })
	// the merge sends no push, whatever state it leaves.
	eventually(t, "the merged thread is quiet", func() bool {
		for _, d := range h.e.Snapshot() {
			if d.ID == id {
				return d.PushQuiet
			}
		}
		return false
	})
	if !hasEvent(h.events(id), "decision.closed", "Auto-approved") {
		t.Fatal("no auto-approved answer in the thread")
	}
	if c := changeOf(h, id, c.ID); c.AutoApproved == nil || c.AutoApproved.Repo != "acme/app" {
		t.Fatalf("the board does not say it: %+v", c.AutoApproved)
	}
	// A second ask in an opted-in repo merges when its checks pass.
	observe(core.ChecksPending)
	callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "reason": "again", "after": "follow up"})
	time.Sleep(100 * time.Millisecond)
	if h.r.n() != 1 {
		t.Fatalf("merged with pending checks: %d", h.r.n())
	}
	observe(core.ChecksPass)
	eventually(t, "the second merge ran on green", func() bool { return h.r.n() == 2 })

	// The setting is stored: a new engine on the same database has it.
	h2 := startHarness(t, h.dir, h.db, time.Minute)
	if got := h2.e.AutoMergeRepos(); len(got) == 0 || !got[0].On {
		t.Fatalf("after restart %+v", got)
	}
	if r := h2.cmd(core.KindAutoMergeSet, "", core.Args{"repo": "acme/app", "on": false}); !r.OK {
		t.Fatalf("unset: %+v", r)
	}
	for _, r := range h2.e.AutoMergeRepos() {
		if r.On {
			t.Fatalf("still on: %+v", r)
		}
	}
}

// SPEC V0.205, V0.automerge-noci-and-running: while an open ask is held for
// Fyr to handle itself (for example a stale green being refreshed by a branch
// update while the agent runs), it is not in Needs you, and it becomes the
// owner's again when the repo is turned off.
func TestSelfMergingAskReadsWorking(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	const mainSHA = "9999999ccccccccccccccccccccccccccccccccc"
	h := newHarness(t, time.Minute)
	id := h.create("x")
	h.wait(id, "done", state(core.Done))
	url := "https://github.com/acme/app/pull/9"
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		mainAt := now.Add(-2 * time.Minute)
		ciAt := now.Add(-5 * time.Minute)
		c := core.ChangePRObserved(t, core.PR{
			URL: url, Repo: "acme/app", Number: 9, State: "OPEN",
			Checks: core.ChecksPass, Head: head, MergeState: "CLEAN", Base: "main",
			Main: mainSHA, MainAt: &mainAt, CIAt: &ciAt,
		}, now)
		c.BranchUpdate = &core.BranchUpdate{From: head, Main: mainSHA, At: now}
		t.Running = true
		t.RunStartedAt = &now
		return nil
	})
	c := changeOf(h, id, "pr:acme/app#9")
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": "acme/app", "on": true}); !r.OK {
		t.Fatalf("set: %+v", r)
	}
	if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "reason": "green", "after": "follow up"}); isErr {
		t.Fatalf("change_request: %s", out)
	}
	attention := func() core.State {
		for _, d := range h.e.Snapshot() {
			if d.ID == id {
				return d.Attention.State
			}
		}
		return ""
	}
	eventually(t, "the ask reads working", func() bool { return attention() == core.Working })
	if h.r.n() != 0 {
		t.Fatalf("merged stale PR during branch update: %d", h.r.n())
	}
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": "acme/app", "on": false}); !r.OK {
		t.Fatalf("unset: %+v", r)
	}
	eventually(t, "the ask is the owner's again", func() bool { return attention() == core.Asking })
}

// SPEC V0.102, V0.112, V0.automerge-noci-and-running: engine auto-merges a
// confirmed no-CI repo (ChecksNone) when opted in (not when off, not when
// ChecksPending), and auto-merges explicit head-bound asks while a thread is
// running or has background tasks without settling early.
func TestAutoMergeNoCIRepoAndRunningThread(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"

	t.Run("confirmed no-CI repo", func(t *testing.T) {
		h := newHarness(t, time.Minute)
		id := h.create("infra")
		h.wait(id, "done", state(core.Done))
		url := "https://github.com/acme/infra/pull/5"
		observe := func(checks core.Checks) {
			coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
				core.PRObserved(t, core.PR{
					URL: url, Repo: "acme/infra", Number: 5, State: core.PROpen,
					Checks: checks, Head: head, MergeState: "CLEAN",
				}, now)
				return nil
			})
		}
		observe(core.ChecksNone)
		c := changeOf(h, id, "pr:acme/infra#5")
		if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "verify"}); isErr {
			t.Fatalf("change_request: %s", out)
		}
		// Repo not opted in: waits for owner.
		time.Sleep(100 * time.Millisecond)
		if h.r.n() != 0 {
			t.Fatalf("merged no-CI repo without opt-in: %d", h.r.n())
		}
		// Opt repo in: auto-merges confirmed ChecksNone immediately.
		if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": "acme/infra", "on": true}); !r.OK {
			t.Fatalf("set: %+v", r)
		}
		eventually(t, "no-CI PR auto-merged", func() bool { return h.r.n() == 1 })
		h.r.mu.Lock()
		call := h.r.calls[0]
		h.r.mu.Unlock()
		if call.Action != core.FyrMerge || call.Args["head"] != head || call.Args["auto"] != "acme/infra" {
			t.Fatalf("ran %+v", call)
		}
		// V0.112 preserved: ChecksPending on an opted-in repo still waits.
		observe(core.ChecksPending)
		if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "verify"}); isErr {
			t.Fatalf("change_request pending: %s", out)
		}
		time.Sleep(100 * time.Millisecond)
		if h.r.n() != 1 {
			t.Fatalf("merged with ChecksPending: %d", h.r.n())
		}
	})

	t.Run("running thread and background task", func(t *testing.T) {
		h := newHarness(t, time.Minute)
		id := h.create("running")
		h.wait(id, "done", state(core.Done))
		if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": "acme/app", "on": true}); !r.OK {
			t.Fatalf("set: %+v", r)
		}
		url := "https://github.com/acme/app/pull/15"
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{
				URL: url, Repo: "acme/app", Number: 15, State: core.PROpen,
				Checks: core.ChecksPass, Head: head, MergeState: "CLEAN",
			}, now)
			t.Running = true
			t.RunStartedAt = &now
			return nil
		})
		c := changeOf(h, id, "pr:acme/app#15")
		if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "settle": true}); isErr {
			t.Fatalf("change_request while running: %s", out)
		}
		eventually(t, "auto-merged while running", func() bool { return h.r.n() == 1 })
		// Still running: settleOnLand must wait until idle.
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{
				URL: url, Repo: "acme/app", Number: 15, State: core.PRMerged,
				Checks: core.ChecksPass, Head: head,
			}, now)
			return nil
		})
		if th, _ := h.e.Thread(id); th.Settle.At != nil {
			t.Fatalf("settled while still running: %+v", th.Settle)
		}

		// Background task on an idle thread also auto-merges immediately.
		id2 := h.create("bg-task")
		h.wait(id2, "done", state(core.Done))
		url2 := "https://github.com/acme/app/pull/16"
		coretest.Patch(h.e, id2, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{
				URL: url2, Repo: "acme/app", Number: 16, State: core.PROpen,
				Checks: core.ChecksPass, Head: head, MergeState: "CLEAN",
			}, now)
			t.Tasks = []core.Task{{ID: "k1", Status: core.TaskRunning, Background: true, Type: "local_bash"}}
			return nil
		})
		c2 := changeOf(h, id2, "pr:acme/app#16")
		if out, isErr := callAs(t, h.e, id2, "change_request", map[string]any{"change": c2.ID, "ask": "merge", "after": "monitor"}); isErr {
			t.Fatalf("change_request with background task: %s", out)
		}
		eventually(t, "auto-merged with background task", func() bool { return h.r.n() == 2 })
	})
}

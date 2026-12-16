package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

// V0.merge-settle: change_request's settle: true stores the intent on the
// change with the project's "Agent says done" as the engine reads it; without
// it nothing is stored.
func TestChangeRequestSettleReadsTheProject(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	h := newHarness(t, time.Minute)
	ws := filepath.Join(h.dir, "acme")
	os.MkdirAll(ws, 0o755)
	h.cmd("project.create", "", core.Args{"name": "acme", "folder": ws})
	ask := func(name string, n int, settle bool) *core.Change {
		id := h.cmd("thread.create", "", core.Args{"cwd": ws, "text": name}).ThreadID
		h.wait(id, "done", state(core.Done))
		url := "https://github.com/acme/app/pull/" + string(rune('0'+n))
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{URL: url, Repo: "acme/app", Number: n, State: "OPEN", Checks: core.ChecksPending, Head: head, MergeState: "CLEAN"}, now)
			return nil
		})
		c := changeOf(h, id, "pr:acme/app#"+string(rune('0'+n)))
		args := map[string]any{"change": c.ID, "ask": "merge"}
		if settle {
			args["settle"] = true
		} else {
			args["after"] = "follow up"
		}
		out, isErr := callAs(t, h.e, id, "change_request", args)
		if isErr || settle != strings.Contains(out, "acts as if you called settle_request") {
			t.Fatalf("change_request settle=%v: %v %q", settle, isErr, out)
		}
		return changeOf(h, id, c.ID)
	}
	if c := ask("x1", 1, false); c.SettleOnLand != nil {
		t.Fatalf("an ask without settle stored one: %+v", c.SettleOnLand)
	}
	if c := ask("x2", 2, true); c.SettleOnLand == nil || c.SettleOnLand.Auto || c.SettleOnLand.Why != "PR #2 merged" {
		t.Fatalf("Ask me: %+v", c.SettleOnLand)
	}
	p := projectOf(h.e, h.cmd("thread.create", "", core.Args{"cwd": ws, "text": "x4"}).ThreadID)
	if up := h.e.Command(api.Cmd{CommandID: "u1", Action: "project.update", Args: core.Args{"id": p.ID, "agentSettle": "auto"}}); !up.OK {
		t.Fatalf("%+v", up)
	}
	if c := ask("x3", 3, true); c.SettleOnLand == nil || !c.SettleOnLand.Auto {
		t.Fatalf("Settle: %+v", c.SettleOnLand)
	}
}

type effectFunc func(context.Context, string, core.EffectReq) (string, error)

func (f effectFunc) Run(ctx context.Context, threadID string, req core.EffectReq) (string, error) {
	return f(ctx, threadID, req)
}

// V0.merge-settle-land-race (V0.merge-settle, V0.merge-then-stage, SPEC 5.10):
// e.OnPR runs after e.land applies effect.result, never inside runFyr before
// land, so an immediate PR poll observing MERGED cannot race ahead of
// effect.result and wake an agent that passed settle: true or then: "<stage>".
func TestMergeOnPRRunsAfterEffectResultLands(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	for _, tc := range []struct {
		name string
		then string
	}{
		{name: "settle"},
		{name: "then", then: "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, pid, _ := playbookProject(t)
			if tc.then != "" {
				if r := h.cmd(core.KindProjectLearn, "", core.Args{"id": pid, "slot": "stage", "name": tc.then, "how": "automatic on merge"}); !r.OK {
					t.Fatalf("%+v", r)
				}
			}
			p := projectByID(h, pid)
			id := h.cmd("thread.create", "", core.Args{"cwd": p.Folder, "text": "x"}).ThreadID
			h.wait(id, "done", state(core.Done))
			th0, _ := h.e.Thread(id)
			runsBefore := th0.RunEnds

			url := "https://github.com/acme/app/pull/42"
			observe := func(st core.PRState) {
				now := time.Now()
				_, err := h.e.Apply(core.Input{
					Source: core.Observer(core.ObsGitHub),
					Kind:   core.KindPRObserved,
					Thread: id,
					Args:   core.PR{URL: url, Repo: "acme/app", Number: 42, State: st, Checks: core.ChecksPass, Head: head, MergeState: "CLEAN", CheckedAt: &now},
				})
				if err != nil {
					t.Errorf("PRObserved(%s): %v", st, err)
				}
			}
			observe("OPEN")
			c := changeOf(h, id, "pr:acme/app#42")
			args := map[string]any{"change": c.ID, "ask": "merge"}
			if tc.then != "" {
				args["then"] = tc.then
			} else {
				args["settle"] = true
			}
			if out, isErr := callAs(t, h.e, id, "change_request", args); isErr {
				t.Fatalf("change_request: %s", out)
			}

			var onPRCalled atomic.Bool
			var resultSeenBeforeOnPR atomic.Bool
			h.e.OnPR = func(threadID string) {
				if threadID != id {
					return
				}
				if hasEvent(h.events(id), "effect.result", `"action":"pr.merge"`) {
					resultSeenBeforeOnPR.Store(true)
				}
				observe("MERGED")
				onPRCalled.Store(true)
			}

			// Opt the repo in to auto-merge so the ask runs immediately.
			if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": "acme/app", "on": true}); !r.OK {
				t.Fatalf("autoMerge: %+v", r)
			}
			eventually(t, "OnPR observed merge", onPRCalled.Load)
			eventually(t, "effect.result landed", func() bool {
				return hasEvent(h.events(id), "effect.result", `"action":"pr.merge"`)
			})
			if !resultSeenBeforeOnPR.Load() {
				t.Fatal("OnPR ran before effect.result landed")
			}
			// Give any spurious wake a chance to start.
			time.Sleep(150 * time.Millisecond)
			th, _ := h.e.Thread(id)
			if th.Running || th.Starting != nil || th.RunEnds != runsBefore {
				t.Fatalf("agent was woken after %s merge: running=%v starting=%v runEnds=%d (was %d) queue=%+v",
					tc.name, th.Running, th.Starting, th.RunEnds, runsBefore, th.Feed.Queue)
			}
			if tc.then != "" {
				if !hasEvent(h.events(id), "effect.result", `"then":"dev"`) {
					t.Fatalf("effect.result missing then field: %+v", h.events(id))
				}
			} else {
				if !hasEvent(h.events(id), "effect.result", `"settles":true`) {
					t.Fatalf("effect.result missing settles field: %+v", h.events(id))
				}
			}
		})
	}
}

// V0.merge-settle-land-race (V0.merge-settle, V0.merge-then-stage, SPEC 5.12):
// even if a concurrent periodic GitHub poll observes MERGED while gh pr merge
// is still returning (before e.land runs), effect.result still carries settles
// or then and never wakes the agent.
func TestMergeConcurrentPollBeforeEffectResultDoesNotWake(t *testing.T) {
	t.Parallel()
	const head = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	for _, tc := range []struct {
		name string
		then string
	}{
		{name: "settle"},
		{name: "then", then: "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, pid, _ := playbookProject(t)
			if tc.then != "" {
				if r := h.cmd(core.KindProjectLearn, "", core.Args{"id": pid, "slot": "stage", "name": tc.then, "how": "automatic on merge"}); !r.OK {
					t.Fatalf("%+v", r)
				}
			}
			p := projectByID(h, pid)
			id := h.cmd("thread.create", "", core.Args{"cwd": p.Folder, "text": "x"}).ThreadID
			h.wait(id, "done", state(core.Done))
			th0, _ := h.e.Thread(id)
			runsBefore := th0.RunEnds

			url := "https://github.com/acme/app/pull/43"
			observe := func(st core.PRState) {
				now := time.Now()
				_, err := h.e.Apply(core.Input{
					Source: core.Observer(core.ObsGitHub),
					Kind:   core.KindPRObserved,
					Thread: id,
					Args:   core.PR{URL: url, Repo: "acme/app", Number: 43, State: st, Checks: core.ChecksPass, Head: head, MergeState: "CLEAN", CheckedAt: &now},
				})
				if err != nil {
					t.Errorf("PRObserved(%s): %v", st, err)
				}
			}
			observe("OPEN")
			c := changeOf(h, id, "pr:acme/app#43")
			args := map[string]any{"change": c.ID, "ask": "merge"}
			if tc.then != "" {
				args["then"] = tc.then
			} else {
				args["settle"] = true
			}
			if out, isErr := callAs(t, h.e, id, "change_request", args); isErr {
				t.Fatalf("change_request: %s", out)
			}

			// Simulate a periodic poll observing MERGED right after gh pr merge
			// succeeds on GitHub and before e.land runs.
			h.e.Effects = effectFunc(func(ctx context.Context, threadID string, req core.EffectReq) (string, error) {
				observe("MERGED")
				return "merged", nil
			})

			if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": "acme/app", "on": true}); !r.OK {
				t.Fatalf("autoMerge: %+v", r)
			}
			eventually(t, "effect.result landed", func() bool {
				return hasEvent(h.events(id), "effect.result", `"action":"pr.merge"`)
			})
			time.Sleep(150 * time.Millisecond)
			th, _ := h.e.Thread(id)
			if th.Running || th.Starting != nil || th.RunEnds != runsBefore {
				t.Fatalf("agent was woken after concurrent poll on %s merge: running=%v starting=%v runEnds=%d (was %d) queue=%+v",
					tc.name, th.Running, th.Starting, th.RunEnds, runsBefore, th.Feed.Queue)
			}
			if tc.then != "" {
				if !hasEvent(h.events(id), "effect.result", `"then":"dev"`) {
					t.Fatalf("effect.result missing then field: %+v", h.events(id))
				}
			} else {
				if !hasEvent(h.events(id), "effect.result", `"settles":true`) {
					t.Fatalf("effect.result missing settles field: %+v", h.events(id))
				}
			}
		})
	}
}

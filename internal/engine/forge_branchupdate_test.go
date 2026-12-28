package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
	"github.com/meros/fyr/internal/github"
	"github.com/meros/fyr/internal/mergetrain"
)

// SPEC 8.4: on an auto-merge repo without scripts/merge-queue.sh, stale-green
// PRs update one at a time (oldest ask first), preserve their merge ask and
// settle intent across Fyr's branch update, and auto-merge once fresh CI turns
// green.
func TestStaleBranchUpdateSerializesAndAutoMerges(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	const repo = "acme/solo"
	sha := func(tag string, n int) string { return fmt.Sprintf("%s%02d%036d", tag, n, 0) }
	url := func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) }
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }
	main1, main2 := sha("cc", 1), sha("cc", 2)

	ids := map[int]string{}
	observe := func(n int, f func(p *core.PR)) {
		p := core.PR{
			URL: url(n), Repo: repo, Number: n, State: core.PROpen,
			Checks: core.ChecksPass, Head: sha("aa", n), MergeState: "CLEAN", Base: "main",
			Main: main1, MainAt: at(10), CIAt: at(5),
		}
		f(&p)
		coretest.Patch(h.e, ids[n], func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, p, now)
			return nil
		})
	}
	open := func(n int) {
		ids[n] = h.create(fmt.Sprintf("pr %d", n))
		h.wait(ids[n], "done", state(core.Done))
		observe(n, func(*core.PR) {})
		c := changeOf(h, ids[n], fmt.Sprintf("pr:%s#%d", repo, n))
		if out, isErr := callAs(t, h.e, ids[n], "change_request", map[string]any{"change": c.ID, "ask": "merge", "settle": true}); isErr {
			t.Fatalf("change_request #%d: %s", n, out)
		}
		time.Sleep(5 * time.Millisecond)
	}
	open(10)
	open(11)

	var mu sync.Mutex
	var updated []string
	h.e.Forge = &fakeForge{
		e: h.e, t: t,
		updateBranch: func(_ context.Context, prURL, expectedHead string) (string, error) {
			mu.Lock()
			updated = append(updated, prURL+"@"+expectedHead[:4])
			mu.Unlock()
			if prURL == url(10) {
				return sha("bb", 10), nil
			}
			return sha("bb", 11), nil
		},
	}
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
		t.Fatalf("set autoMerge: %+v", r)
	}

	// First pass: only #10 (oldest ask) updates; #11 queues behind #10.
	h.e.TrainOnce(context.Background())
	if !slices.Equal(updated, []string{url(10) + "@aa10"}) {
		t.Fatalf("updated = %v, want only #10", updated)
	}
	th10, _ := h.e.Thread(ids[10])
	if len(th10.HeldAsks) != 1 || th10.HeldAsks[0].Effect.Args["head"] != sha("bb", 10) {
		t.Fatalf("#10 ask not rebound and held: dec=%d held=%+v", len(th10.Decisions), th10.HeldAsks)
	}
	if c10 := changeOf(h, ids[10], fmt.Sprintf("pr:%s#10", repo)); c10 == nil || c10.SettleOnLand == nil {
		t.Fatalf("#10 lost SettleOnLand: %+v", c10)
	}
	// #11 is queued behind #10 (Waiting, not NeedsYou).
	found11 := false
	for _, d := range h.e.Snapshot() {
		if d.ID == ids[11] {
			found11 = true
			if d.Attention.State != core.Waiting || !strings.Contains(d.Attention.Reason, "after #10") {
				t.Fatalf("#11 attention = %+v, want Waiting after #10", d.Attention)
			}
		}
	}
	if !found11 {
		t.Fatal("#11 missing from snapshot")
	}

	// Second pass while #10's CI is still pending: #11 still waits.
	h.e.TrainOnce(context.Background())
	if len(updated) != 1 {
		t.Fatalf("#11 updated while #10 CI pending: %v", updated)
	}

	// #10's fresh CI passes on bb10: auto-merges #10 on bb10!
	observe(10, func(p *core.PR) {
		p.Head = sha("bb", 10)
		p.Checks = core.ChecksPass
		p.Main, p.MainAt, p.CIAt = main1, at(10), at(12)
	})
	eventually(t, "#10 auto-merged on updated head", func() bool { return h.r.n() == 1 })
	h.r.mu.Lock()
	call0 := h.r.calls[0]
	h.r.mu.Unlock()
	if call0.Args["head"] != sha("bb", 10) || call0.Args["pr"] != url(10) {
		t.Fatalf("merged %+v, want #10@bb10", call0)
	}

	// #10 lands -> main moves to main2 -> #11 updates directly to main2!
	observe(10, func(p *core.PR) { p.Head = sha("bb", 10); p.State = core.PRMerged; p.MergeSHA = main2 })
	observe(11, func(p *core.PR) { p.Main, p.MainAt, p.CIAt = main2, at(15), at(5) })
	h.e.TrainOnce(context.Background())
	if !slices.Equal(updated, []string{url(10) + "@aa10", url(11) + "@aa11"}) {
		t.Fatalf("updated = %v, want #10 then #11", updated)
	}

	// #11's fresh CI passes on bb11: auto-merges #11 on bb11!
	observe(11, func(p *core.PR) {
		p.Head = sha("bb", 11)
		p.Checks = core.ChecksPass
		p.Main, p.MainAt, p.CIAt = main2, at(15), at(17)
	})
	eventually(t, "#11 auto-merged on updated head", func() bool { return h.r.n() == 2 })
	h.r.mu.Lock()
	call1 := h.r.calls[1]
	h.r.mu.Unlock()
	if call1.Args["head"] != sha("bb", 11) || call1.Args["pr"] != url(11) {
		t.Fatalf("merged %+v, want #11@bb11", call1)
	}
}

// A repo WITH scripts/merge-queue.sh uses the merge train instead of
// updatePullRequestBranch.
func TestStaleBranchUpdateSkippedWhenMergeQueueExists(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	const repo = "acme/trained"
	head := "aaaa000000000000000000000000000000000001"
	mainSHA := "cccc000000000000000000000000000000000001"
	prURL := "https://github.com/" + repo + "/pull/1"
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }

	id := h.create("pr 1")
	h.wait(id, "done", state(core.Done))
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{
			URL: prURL, Repo: repo, Number: 1, State: core.PROpen,
			Checks: core.ChecksPass, Head: head, MergeState: "CLEAN", Base: "main",
			Main: mainSHA, MainAt: at(10), CIAt: at(5),
		}, now)
		return nil
	})
	c := changeOf(h, id, "pr:"+repo+"#1")
	if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "follow up"}); isErr {
		t.Fatalf("change_request: %s", out)
	}
	dir := t.TempDir()
	h.e.mu.Lock()
	h.e.projects["p_tr"] = &core.Project{ID: "p_tr", Name: "trained", Folder: dir}
	h.e.mu.Unlock()
	h.e.trainRepos = map[string]string{dir: repo}

	trainRan := false
	h.e.TrainGate = func(_ context.Context, _ string, prs []int) mergetrain.Result {
		trainRan = true
		return mergetrain.Result{OK: true, Main: mainSHA}
	}
	h.e.Forge = &fakeForge{
		e: h.e, t: t,
		commitStatus: func(context.Context, string, string, string) (string, error) { return "", nil },
		updateBranch: func(context.Context, string, string) (string, error) {
			t.Fatal("UpdateBranch called on a repo with scripts/merge-queue.sh")
			return "", nil
		},
	}
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
		t.Fatalf("set: %+v", r)
	}
	h.e.TrainOnce(context.Background())
	if !trainRan {
		t.Fatal("expected merge train to run")
	}
}

// A conflict during UpdateBranch closes the merge ask (waking the agent to
// rebase) and unblocks the next stale PR in the same repo.
func TestStaleBranchUpdateConflictClosesAskAndAdvancesQueue(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	const repo = "acme/solo"
	sha := func(tag string, n int) string { return fmt.Sprintf("%s%02d%036d", tag, n, 0) }
	url := func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) }
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }
	main1 := sha("cc", 1)

	ids := map[int]string{}
	for _, n := range []int{10, 11} {
		ids[n] = h.create(fmt.Sprintf("pr %d", n))
		h.wait(ids[n], "done", state(core.Done))
		coretest.Patch(h.e, ids[n], func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{
				URL: url(n), Repo: repo, Number: n, State: core.PROpen,
				Checks: core.ChecksPass, Head: sha("aa", n), MergeState: "CLEAN", Base: "main",
				Main: main1, MainAt: at(10), CIAt: at(5),
			}, now)
			return nil
		})
		c := changeOf(h, ids[n], fmt.Sprintf("pr:%s#%d", repo, n))
		if out, isErr := callAs(t, h.e, ids[n], "change_request", map[string]any{"change": c.ID, "ask": "merge", "settle": true}); isErr {
			t.Fatalf("change_request #%d: %s", n, out)
		}
		time.Sleep(5 * time.Millisecond)
	}

	var calls []string
	h.e.Forge = &fakeForge{
		e: h.e, t: t,
		updateBranch: func(_ context.Context, prURL, _ string) (string, error) {
			calls = append(calls, prURL)
			if prURL == url(10) {
				return "", fmt.Errorf("%w: cannot merge cleanly", github.ErrBranchConflict)
			}
			return sha("bb", 11), nil
		},
	}
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
		t.Fatalf("set: %+v", r)
	}

	// Pass 1: #10 conflicts -> ask closes, PR marked conflicting.
	h.e.TrainOnce(context.Background())
	th10, _ := h.e.Thread(ids[10])
	c10 := changeOf(h, ids[10], fmt.Sprintf("pr:%s#10", repo))
	if len(th10.Decisions) != 0 || len(th10.HeldAsks) != 0 || c10 == nil || !c10.PR.Conflict {
		t.Fatalf("#10 after conflict: dec=%d held=%d c10=%+v", len(th10.Decisions), len(th10.HeldAsks), c10)
	}
	if c10.SettleOnLand != nil {
		t.Fatal("#10 kept SettleOnLand after conflict")
	}

	// Pass 2: #10 is not retried; #11 updates cleanly!
	h.e.TrainOnce(context.Background())
	if !slices.Equal(calls, []string{url(10), url(11)}) {
		t.Fatalf("calls = %v, want [#10, #11]", calls)
	}
	th11, _ := h.e.Thread(ids[11])
	if len(th11.HeldAsks) != 1 || th11.HeldAsks[0].Effect.Args["head"] != sha("bb", 11) {
		t.Fatalf("#11 not updated: dec=%d held=%+v", len(th11.Decisions), th11.HeldAsks)
	}
}

// Repeated updates on a fast-moving main stop at core.MaxBranchUpdates,
// transient errors cap at MaxBranchUpdateRetries, and workflow scope refusals
// are skipped cleanly without closing the ask.
func TestStaleBranchUpdateCapsAndErrors(t *testing.T) {
	t.Parallel()
	const repo = "acme/solo"
	sha := func(tag string, n int) string { return fmt.Sprintf("%s%02d%036d", tag, n, 0) }
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }

	t.Run("cap at MaxBranchUpdates", func(t *testing.T) {
		h := newHarness(t, time.Minute)
		prURL := fmt.Sprintf("https://github.com/%s/pull/20", repo)
		id := h.create("pr 20")
		h.wait(id, "done", state(core.Done))
		observe := func(head, mainSHA string, ciM, mainM int) {
			coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
				core.PRObserved(t, core.PR{
					URL: prURL, Repo: repo, Number: 20, State: core.PROpen,
					Checks: core.ChecksPass, Head: head, MergeState: "CLEAN", Base: "main",
					Main: mainSHA, MainAt: at(mainM), CIAt: at(ciM),
				}, now)
				return nil
			})
		}
		observe(sha("aa", 0), sha("cc", 0), 1, 2)
		c := changeOf(h, id, "pr:"+repo+"#20")
		if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "follow up"}); isErr {
			t.Fatalf("change_request: %s", out)
		}
		updates := 0
		h.e.Forge = &fakeForge{
			e: h.e, t: t,
			updateBranch: func(context.Context, string, string) (string, error) {
				updates++
				return sha("aa", updates), nil
			},
		}
		if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
			t.Fatalf("set: %+v", r)
		}
		for i := range core.MaxBranchUpdates + 2 {
			h.e.TrainOnce(context.Background())
			if i < core.MaxBranchUpdates {
				// Simulate CI finishing on the new head, but main moved again!
				observe(sha("aa", updates), sha("cc", i+1), 10+i*2, 11+i*2)
			}
		}
		if updates != core.MaxBranchUpdates {
			t.Fatalf("updates = %d, want %d", updates, core.MaxBranchUpdates)
		}
		// Ask stays open for the owner.
		th, _ := h.e.Thread(id)
		if len(th.Decisions) != 1 {
			t.Fatalf("decisions = %d, want 1", len(th.Decisions))
		}
	})

	t.Run("transient retries capped and scope refusal skipped", func(t *testing.T) {
		h := newHarness(t, time.Minute)
		prURL := fmt.Sprintf("https://github.com/%s/pull/21", repo)
		id := h.create("pr 21")
		h.wait(id, "done", state(core.Done))
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{
				URL: prURL, Repo: repo, Number: 21, State: core.PROpen,
				Checks: core.ChecksPass, Head: sha("aa", 21), MergeState: "CLEAN", Base: "main",
				Main: sha("cc", 1), MainAt: at(10), CIAt: at(5),
			}, now)
			return nil
		})
		c := changeOf(h, id, "pr:"+repo+"#21")
		if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "after": "follow up"}); isErr {
			t.Fatalf("change_request: %s", out)
		}
		tries := 0
		h.e.Forge = &fakeForge{
			e: h.e, t: t,
			updateBranch: func(context.Context, string, string) (string, error) {
				tries++
				return "", errors.New("HTTP 502 Bad Gateway")
			},
		}
		if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
			t.Fatalf("set: %+v", r)
		}
		for range MaxBranchUpdateRetries + 2 {
			h.e.TrainOnce(context.Background())
		}
		if tries != MaxBranchUpdateRetries {
			t.Fatalf("transient tries = %d, want %d", tries, MaxBranchUpdateRetries)
		}

		// Workflow scope refusal stops on first try and leaves ask open.
		prURL2 := fmt.Sprintf("https://github.com/%s/pull/22", repo)
		id2 := h.create("pr 22")
		h.wait(id2, "done", state(core.Done))
		coretest.Patch(h.e, id2, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{
				URL: prURL2, Repo: repo, Number: 22, State: core.PROpen,
				Checks: core.ChecksPass, Head: sha("aa", 22), MergeState: "CLEAN", Base: "main",
				Main: sha("cc", 1), MainAt: at(10), CIAt: at(5),
			}, now)
			return nil
		})
		c2 := changeOf(h, id2, "pr:"+repo+"#22")
		if out, isErr := callAs(t, h.e, id2, "change_request", map[string]any{"change": c2.ID, "ask": "merge", "after": "follow up"}); isErr {
			t.Fatalf("change_request: %s", out)
		}
		scopeTries := 0
		h.e.Forge = &fakeForge{
			e: h.e, t: t,
			updateBranch: func(context.Context, string, string) (string, error) {
				scopeTries++
				return "", errors.New("refusing to allow an OAuth App to create or update workflow without `workflow` scope")
			},
		}
		h.e.TrainOnce(context.Background())
		h.e.TrainOnce(context.Background())
		if scopeTries != 1 {
			t.Fatalf("scopeTries = %d, want 1", scopeTries)
		}
		th2, _ := h.e.Thread(id2)
		c2After := changeOf(h, id2, "pr:"+repo+"#22")
		if len(th2.Decisions) != 1 || c2After == nil || c2After.PR.Conflict {
			t.Fatalf("scope refusal damaged ask: dec=%d c2=%+v", len(th2.Decisions), c2After)
		}
	})
}

// A stale PR waits when another PR in the same repo already has a merge in
// flight, so it updates once onto the post-merge main instead of twice.
func TestStaleBranchUpdateWaitsForInFlightMerge(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	const repo = "acme/solo"
	sha := func(tag string, n int) string { return fmt.Sprintf("%s%02d%036d", tag, n, 0) }
	url := func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) }
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }
	main1 := sha("cc", 1)

	id10 := h.create("pr 10")
	h.wait(id10, "done", state(core.Done))
	coretest.Patch(h.e, id10, func(t *core.Thread, now time.Time) []core.Event {
		c := core.ChangePRObserved(t, core.PR{
			URL: url(10), Repo: repo, Number: 10, State: core.PROpen,
			Checks: core.ChecksPass, Head: sha("aa", 10), MergeState: "CLEAN", Base: "main",
			Main: main1, MainAt: at(10), CIAt: at(11),
		}, now)
		c.Merging = &core.Merging{Head: sha("aa", 10), At: now}
		return nil
	})

	id11 := h.create("pr 11")
	h.wait(id11, "done", state(core.Done))
	coretest.Patch(h.e, id11, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{
			URL: url(11), Repo: repo, Number: 11, State: core.PROpen,
			Checks: core.ChecksPass, Head: sha("aa", 11), MergeState: "CLEAN", Base: "main",
			Main: main1, MainAt: at(10), CIAt: at(5),
		}, now)
		return nil
	})
	c11 := changeOf(h, id11, fmt.Sprintf("pr:%s#11", repo))
	if out, isErr := callAs(t, h.e, id11, "change_request", map[string]any{"change": c11.ID, "ask": "merge", "settle": true}); isErr {
		t.Fatalf("change_request #11: %s", out)
	}

	called := 0
	h.e.Forge = &fakeForge{
		e: h.e, t: t,
		updateBranch: func(context.Context, string, string) (string, error) {
			called++
			return sha("bb", 11), nil
		},
	}
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
		t.Fatalf("set: %+v", r)
	}

	h.e.TrainOnce(context.Background())
	if called != 0 {
		t.Fatalf("updated #11 while #10 was InMerge")
	}
	if c11 := changeOf(h, id11, fmt.Sprintf("pr:%s#11", repo)); c11.BranchUpdate == nil || c11.BranchUpdate.After != 10 {
		t.Fatalf("#11 not queued behind #10: %+v", c11.BranchUpdate)
	}

	// #10 finishes merging -> #11 updates!
	coretest.Patch(h.e, id10, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{URL: url(10), Repo: repo, Number: 10, State: core.PRMerged, Head: sha("aa", 10)}, now)
		return nil
	})
	h.e.TrainOnce(context.Background())
	if called != 1 {
		t.Fatalf("called = %d, want 1 after #10 landed", called)
	}
}

// SPEC 8.4: when GitHub's updatePullRequestBranch succeeds without error yet
// still returns the pre-update headRefOid (async merge commit creation), Fyr
// keeps the branch update active instead of aborting, so when the next PR poll
// observes the new merge commit the merge ask rebinds and auto-merges once CI
// turns green rather than closing with "the head moved".
func TestStaleBranchUpdateAsyncStaleHeadRebindsOnNextPoll(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	const repo = "acme/solo"
	sha := func(tag string, n int) string { return fmt.Sprintf("%s%02d%036d", tag, n, 0) }
	url := fmt.Sprintf("https://github.com/%s/pull/10", repo)
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }
	oldHead, newHead, main1 := sha("aa", 10), sha("bb", 10), sha("cc", 1)

	id := h.create("pr 10")
	h.wait(id, "done", state(core.Done))
	observe := func(p core.PR) {
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, p, now)
			return nil
		})
	}
	observe(core.PR{
		URL: url, Repo: repo, Number: 10, State: core.PROpen,
		Checks: core.ChecksPass, Head: oldHead, MergeState: "CLEAN", Base: "main",
		Main: main1, MainAt: at(10), CIAt: at(5),
	})
	c := changeOf(h, id, fmt.Sprintf("pr:%s#10", repo))
	if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "settle": true}); isErr {
		t.Fatalf("change_request: %s", out)
	}

	calls := 0
	kicked := false
	h.e.OnPR = func(threadID string) {
		if threadID == id {
			kicked = true
		}
	}
	h.e.Forge = &fakeForge{
		e: h.e, t: t,
		updateBranch: func(context.Context, string, string) (string, error) {
			calls++
			// Mutation succeeded with no error, but GitHub returned the old head.
			return oldHead, nil
		},
	}
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
		t.Fatalf("set autoMerge: %+v", r)
	}

	h.e.TrainOnce(context.Background())
	if calls != 1 {
		t.Fatalf("UpdateBranch calls = %d, want 1", calls)
	}
	if !kicked {
		t.Fatal("expected PR poller kick when mutation succeeded with unchanged head")
	}
	c = changeOf(h, id, fmt.Sprintf("pr:%s#10", repo))
	if !c.UpdatingBranch(oldHead) {
		t.Fatalf("BranchUpdate.From cleared prematurely: %+v", c.BranchUpdate)
	}

	// Next poll observes the merge commit GitHub created asynchronously.
	observe(core.PR{
		URL: url, Repo: repo, Number: 10, State: core.PROpen,
		Checks: core.ChecksPending, Head: newHead, MergeState: "UNKNOWN", Base: "main",
		Main: main1, MainAt: at(10), ChecksDone: 0, ChecksTotal: 2,
	})
	th, _ := h.e.Thread(id)
	if len(th.HeldAsks) != 1 || th.HeldAsks[0].Effect.Args["head"] != newHead {
		t.Fatalf("ask not rebound on async merge commit: dec=%d held=%+v", len(th.Decisions), th.HeldAsks)
	}
	c = changeOf(h, id, fmt.Sprintf("pr:%s#10", repo))
	if c.SettleOnLand == nil {
		t.Fatal("SettleOnLand lost across async branch update")
	}

	// Fresh CI passes on newHead: auto-merge lands it!
	observe(core.PR{
		URL: url, Repo: repo, Number: 10, State: core.PROpen,
		Checks: core.ChecksPass, Head: newHead, MergeState: "CLEAN", Base: "main",
		Main: main1, MainAt: at(10), CIAt: at(12),
	})
	eventually(t, "#10 auto-merged on async updated head", func() bool { return h.r.n() == 1 })
	h.r.mu.Lock()
	call0 := h.r.calls[0]
	h.r.mu.Unlock()
	if call0.Args["head"] != newHead || call0.Args["pr"] != url {
		t.Fatalf("merged %+v, want #10@%s", call0, newHead)
	}
}

// SPEC 8.4: when GitHub explicitly reports the PR branch is already up to date
// (ErrAlreadyUpToDate), Fyr aborts the branch update, skips retrying on that
// head/main, and leaves the merge ask open for the owner.
func TestStaleBranchUpdateAlreadyUpToDateSkipsAndLeavesAskOpen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	const repo = "acme/solo"
	head := "aaaa100000000000000000000000000000000000"
	main1 := "cccc010000000000000000000000000000000000"
	url := fmt.Sprintf("https://github.com/%s/pull/10", repo)
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) *time.Time { x := t0.Add(time.Duration(m) * time.Minute); return &x }

	id := h.create("pr 10")
	h.wait(id, "done", state(core.Done))
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{
			URL: url, Repo: repo, Number: 10, State: core.PROpen,
			Checks: core.ChecksPass, Head: head, MergeState: "CLEAN", Base: "main",
			Main: main1, MainAt: at(10), CIAt: at(5),
		}, now)
		return nil
	})
	c := changeOf(h, id, fmt.Sprintf("pr:%s#10", repo))
	if out, isErr := callAs(t, h.e, id, "change_request", map[string]any{"change": c.ID, "ask": "merge", "settle": true}); isErr {
		t.Fatalf("change_request: %s", out)
	}

	calls := 0
	h.e.Forge = &fakeForge{
		e: h.e, t: t,
		updateBranch: func(context.Context, string, string) (string, error) {
			calls++
			return "", fmt.Errorf("%w: Pull request branch is already up to date.", github.ErrAlreadyUpToDate)
		},
	}
	if r := h.cmd(core.KindAutoMergeSet, "", core.Args{"repo": repo, "on": true}); !r.OK {
		t.Fatalf("set autoMerge: %+v", r)
	}

	h.e.TrainOnce(context.Background())
	h.e.TrainOnce(context.Background())
	if calls != 1 {
		t.Fatalf("UpdateBranch calls = %d, want 1", calls)
	}
	th, _ := h.e.Thread(id)
	c = changeOf(h, id, fmt.Sprintf("pr:%s#10", repo))
	if len(th.Decisions) != 1 || c.UpdatingBranch("") {
		t.Fatalf("already-up-to-date did not leave ask open cleanly: dec=%d bu=%+v", len(th.Decisions), c.BranchUpdate)
	}
}

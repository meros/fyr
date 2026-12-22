package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
	"github.com/meros/fyr/internal/github"
)

// #38 (moved from fyrd): the Fyr effects that reach past the host go to
// GitHub or the deployer; a merge forgets the PR tab's cached detail.
func TestOutsideRunsFyrEffects(t *testing.T) {
	t.Parallel()
	url := "https://github.com/acme/app/pull/7"
	views := 0
	gh := func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) > 1 && args[0] == "pr" && args[1] == "view" {
			views++
			return []byte(`{"number":7,"state":"OPEN"}`), nil
		}
		return []byte(`{}`), nil
	}
	client := github.New(github.Options{Gh: gh})
	details := client.PRDetails()
	var deployed []string
	x := Outside{Forge: client, Deploy: func(ctx context.Context, threadID string, req core.EffectReq, dir string) (string, error) {
		deployed = append(deployed, threadID+" "+dir)
		return "deploying", nil
	}}
	ctx := context.Background()
	details.Get(ctx, url, false)
	details.Get(ctx, url, false)
	if views != 1 {
		t.Fatalf("the detail is not cached: %d reads", views)
	}
	if _, err := x.Run(ctx, "t1", core.EffectReq{Action: core.FyrMerge, Args: map[string]any{"pr": url, "method": "bogus"}}); err == nil || !strings.Contains(err.Error(), "merge method") {
		t.Fatalf("merge with a bad method: %v", err)
	}
	details.Get(ctx, url, false)
	if views != 2 {
		t.Fatalf("a merge did not forget the PR's detail: %d reads", views)
	}
	if out, err := x.Run(ctx, "t1", core.EffectReq{Action: core.FyrDeploy, Args: map[string]any{"dir": "/src/fyr"}}); err != nil || out != "deploying" || len(deployed) != 1 || deployed[0] != "t1 /src/fyr" {
		t.Fatalf("deploy: %q %v %v", out, err, deployed)
	}
	if _, err := x.Run(ctx, "t1", core.EffectReq{Action: "nope"}); err == nil || !strings.Contains(err.Error(), "unknown effect") {
		t.Fatalf("unknown effect: %v", err)
	}
}

// #38 (moved from fyrd): the poller watches the PRs of threads that are not
// archived, and its observations come back as Inputs; a provider counts the
// threads on it that are not archived.
func TestPRWatchAndThreadsOn(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	r := e.Command(api.Cmd{CommandID: "c1", Action: "thread.create", Args: core.Args{"cwd": t.TempDir(), "text": "hi", "profile": "p1"}})
	if !r.OK {
		t.Fatalf("create: %+v", r)
	}
	id := r.ThreadID
	url := "https://github.com/acme/app/pull/9"
	coretest.Patch(e, id, func(th *core.Thread, now time.Time) []core.Event {
		core.PRObserved(th, core.PR{URL: url, Repo: "acme/app", Number: 9, State: "OPEN", Checks: core.ChecksPending}, now)
		return nil
	})
	w := PRWatch{E: e}
	if s := w.Snapshot(); len(s) != 1 || s[0] != (github.PRThread{ID: id, URL: url}) {
		t.Fatalf("snapshot %+v", s)
	}
	w.Observe(id, core.PR{URL: url, Repo: "acme/app", Number: 9, State: "OPEN", Checks: "fail"})
	if th, _ := e.Thread(id); th.MainPR() == nil || th.MainPR().Checks != "fail" {
		t.Fatalf("observed PR %+v", th.MainPR())
	}
	if n := e.ThreadsOn("p1"); n != 1 {
		t.Fatalf("threads on p1: %d", n)
	}
	if r := e.Command(api.Cmd{CommandID: "c2", Action: "thread.archive", ThreadID: id}); !r.OK {
		t.Fatalf("archive: %+v", r)
	}
	if s := w.Snapshot(); len(s) != 0 {
		t.Fatalf("an archived thread is watched: %+v", s)
	}
	if n := e.ThreadsOn("p1"); n != 0 {
		t.Fatalf("an archived thread counts: %d", n)
	}
}

// V0.72: a PR that GitHub says does not exist, and a change the owner ended,
// are no longer polled.
func TestEndedPRIsNotPolled(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	r := e.Command(api.Cmd{CommandID: "c1", Action: "thread.create", Args: core.Args{"cwd": t.TempDir(), "text": "hi"}})
	if !r.OK {
		t.Fatalf("create: %+v", r)
	}
	id := r.ThreadID
	gone, mine := "https://github.com/acme/app/pull/88", "https://github.com/acme/app/pull/89"
	w := PRWatch{E: e}
	w.Observe(id, core.PR{URL: gone, Repo: "acme/app", Number: 88, State: "OPEN"})
	w.Observe(id, core.PR{URL: mine, Repo: "acme/app", Number: 89, State: "OPEN"})
	if s := w.Snapshot(); len(s) != 2 {
		t.Fatalf("snapshot %+v", s)
	}
	now := e.Now()
	w.Observe(id, core.PR{URL: gone, Repo: "acme/app", Number: 88, State: core.PRMissing, CheckedAt: &now})
	if s := w.Snapshot(); len(s) != 1 || s[0].URL != mine {
		t.Fatalf("a missing PR is still polled: %+v", s)
	}
	r = e.Command(api.Cmd{CommandID: "c2", Action: core.KindChangeEnd, ThreadID: id, Args: core.Args{"change": "pr:acme/app#89", "reason": "not mine"}})
	if !r.OK {
		t.Fatalf("end: %+v", r)
	}
	if s := w.Snapshot(); len(s) != 0 {
		t.Fatalf("an ended change is still polled: %+v", s)
	}
}

// SPEC 0.5 V0.82: a merged PR whose checks were pending is still polled; a
// self-deploy moves the landed changes of the deployed repo, in any thread,
// whose merge commit is in the build to live through the Input path.
func TestV082SelfDeployAndMergedChecks(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	a, b := bareThread(t, e), bareThread(t, e)
	merged := e.Now().Add(-time.Hour)
	w := PRWatch{E: e}
	obs := func(id, url string, n int, sha string, checks core.Checks) {
		w.Observe(id, core.PR{URL: url, Repo: "meros/fyr", Number: n, State: "MERGED", Checks: checks, MergeSHA: sha, MergedAt: &merged})
	}
	obs(a, "https://github.com/meros/fyr/pull/71", 71, "m71", core.ChecksPending)
	obs(b, "https://github.com/meros/fyr/pull/73", 73, "m73", core.ChecksPass)
	obs(b, "https://github.com/meros/fyr/pull/90", 90, "m90", core.ChecksPass)
	if s := w.Snapshot(); len(s) != 1 || s[0].URL != "https://github.com/meros/fyr/pull/71" {
		t.Fatalf("snapshot %+v", s)
	}
	in := map[string]bool{"m71": true, "m73": true}
	var asked []string
	n := e.SelfDeployed("github.com/meros/fyr", "20261116-073115", func(sha string) bool { asked = append(asked, sha); return in[sha] })
	if n != 2 || len(asked) != 3 {
		t.Fatalf("moved %d, asked %v", n, asked)
	}
	phase := func(id, key string) core.Phase {
		th, _ := e.Thread(id)
		for _, c := range th.Changes {
			if c.Key == key {
				return c.Phase
			}
		}
		return ""
	}
	if phase(a, "pr:meros/fyr#71") != core.PhaseLive || phase(b, "pr:meros/fyr#73") != core.PhaseLive || phase(b, "pr:meros/fyr#90") != core.PhaseLanded {
		t.Fatalf("phases %s %s %s", phase(a, "pr:meros/fyr#71"), phase(b, "pr:meros/fyr#73"), phase(b, "pr:meros/fyr#90"))
	}
	// Another repo's deploy moves nothing.
	if n := e.SelfDeployed("github.com/meros/other", "b2", func(string) bool { return true }); n != 0 {
		t.Fatalf("another repo moved %d", n)
	}
}

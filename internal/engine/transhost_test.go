package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

// V0.handover-filed: a thread handed over from another host is filed by its
// reduce (core.Filed) like any other thread: by its folder when the sender
// chose no project, in the chosen project by hand otherwise; the thread
// invariants check the handed-in thread and find nothing.
func TestHandInFiledByTheReduce(t *testing.T) {
	e, _, _ := bare(t)
	out := invLog(t, e)
	e.ProfileExists = func(id string) bool { return id == "claude" }
	e.HandoverIn = func(string, agent.HandoverInReq) (agent.HandoverInResult, error) {
		return agent.HandoverInResult{Rung: "resume"}, nil
	}
	guardDeps(t, e)
	acme, beta := t.TempDir(), t.TempDir()
	sub := filepath.Join(acme, "app")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	pid := map[string]string{}
	for name, dir := range map[string]string{"acme": acme, "beta": beta} {
		if r := e.Command(api.Cmd{CommandID: NewID("c"), Action: core.KindProjectCreate, Args: core.Args{"name": name, "folder": dir}}); !r.OK {
			t.Fatalf("project.create %s: %+v", name, r)
		}
	}
	e.mu.Lock()
	for id, p := range e.projects {
		pid[p.Name] = id
	}
	e.mu.Unlock()

	cases := []struct {
		name, project, want string
		manual              bool
	}{
		{"by folder", "", pid["acme"], false},
		{"chosen", pid["beta"], pid["beta"], true},
	}
	for _, c := range cases {
		res, err := e.HandIn(context.Background(), HandInSpec{
			FromHostID: "h_a", FromHostName: "host-a", FromThreadID: "t_src",
			Title: "moved", Cwd: sub, ProjectID: c.project, Profile: "claude",
		}, agent.HandoverInReq{})
		if err != nil {
			t.Fatalf("%s: hand-in: %v", c.name, err)
		}
		tid, got := res.ThreadID, res.ProjectID
		e.mu.Lock()
		th := *e.threads[tid]
		e.mu.Unlock()
		if got != c.want || th.ProjectID != c.want || th.ProjectManual != c.manual {
			t.Fatalf("%s: filed in %q (reply %q) manual=%v, want %q manual=%v", c.name, th.ProjectID, got, th.ProjectManual, c.want, c.manual)
		}
		// The reduce picks what Filed picks: a replay of the stored thread
		// files it the same way.
		if id, m := core.Filed(&th, e.projects); id != th.ProjectID || m != th.ProjectManual {
			t.Fatalf("%s: Filed says %q manual=%v, thread has %q manual=%v", c.name, id, m, th.ProjectID, th.ProjectManual)
		}
		e.inv.mu.Lock()
		ring := strings.Join(e.inv.threadRing[tid], "\n")
		e.inv.mu.Unlock()
		if !strings.Contains(ring, core.KindThreadHandedIn) {
			t.Fatalf("%s: thread.handedIn was not checked:\n%s", c.name, ring)
		}
	}
	if strings.Contains(out.String(), "invariant: ") {
		t.Fatalf("invariant violations:\n%s", out.String())
	}
}

// V0.engine-handin: HandIn owns the hand-in. A session that cannot start or
// needs a Brief first leaves no thread behind, the agent manager is called
// without e.mu, and each failure is a typed error, not an HTTP status.
func TestHandInRollsBackAndTypesItsErrors(t *testing.T) {
	e, _, _ := bare(t)
	spec := HandInSpec{FromHostID: "h_a", FromThreadID: "t_src", Title: "moved", Cwd: t.TempDir(), Profile: "claude"}
	if _, err := e.HandIn(context.Background(), spec, agent.HandoverInReq{}); !errors.Is(err, ErrHandInUnsupported) {
		t.Fatalf("no HandoverIn: %v, want ErrHandInUnsupported", err)
	}
	var gotWT string
	reply := func(string) (agent.HandoverInResult, error) { return agent.HandoverInResult{}, nil }
	e.HandoverIn = func(tid string, in agent.HandoverInReq) (agent.HandoverInResult, error) {
		gotWT = in.WorktreeNote
		return reply(tid)
	}
	guardDeps(t, e)
	threads := func() int { e.mu.Lock(); defer e.mu.Unlock(); return len(e.threads) }

	reply = func(string) (agent.HandoverInResult, error) {
		return agent.HandoverInResult{}, errors.New("no session")
	}
	if _, err := e.HandIn(context.Background(), spec, agent.HandoverInReq{WorktreeNote: "stale"}); !errors.Is(err, ErrHandInRefused) || err.Error() != "no session" {
		t.Fatalf("refused: %v, want ErrHandInRefused \"no session\"", err)
	}
	if n := threads(); n != 0 {
		t.Fatalf("refused hand-in left %d threads", n)
	}
	if gotWT != "" {
		t.Fatalf("WorktreeNote %q reached the manager; HandIn sets it", gotWT)
	}

	reply = func(string) (agent.HandoverInResult, error) {
		return agent.HandoverInResult{NeedBrief: true, Note: "brief"}, nil
	}
	res, err := e.HandIn(context.Background(), spec, agent.HandoverInReq{})
	if err != nil || !res.NeedBrief || res.Note != "brief" || res.ThreadID != "" {
		t.Fatalf("need brief: %+v %v", res, err)
	}
	if n := threads(); n != 0 {
		t.Fatalf("need-brief hand-in left %d threads", n)
	}

	for name, c := range map[string]struct {
		spec HandInSpec
		kind error
	}{
		"no profile":     {HandInSpec{Cwd: spec.Cwd}, ErrHandInInvalid},
		"unknown proj":   {HandInSpec{Cwd: spec.Cwd, Profile: "claude", ProjectID: "p_none"}, ErrHandInInvalid},
		"missing folder": {HandInSpec{Cwd: spec.Cwd + "/nope", Profile: "claude"}, ErrHandInInvalid},
	} {
		if _, err := e.HandIn(context.Background(), c.spec, agent.HandoverInReq{}); !errors.Is(err, c.kind) {
			t.Fatalf("%s: %v, want %v", name, err, c.kind)
		}
	}
	if _, err := e.CanHandover("t_none"); !errors.Is(err, ErrHandoverNoThread) {
		t.Fatalf("CanHandover(unknown): %v", err)
	}
	if _, err := e.ExportThread("t_none"); !errors.Is(err, ErrHandoverNoThread) {
		t.Fatalf("ExportThread(unknown): %v", err)
	}
}

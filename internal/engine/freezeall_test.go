package engine

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

// fakeProcs records the freeze and thaw of the host's job control.
type fakeProcs struct {
	mu            sync.Mutex
	froze, thawed int
}

func (p *fakeProcs) FreezeAll() int { p.mu.Lock(); defer p.mu.Unlock(); p.froze++; return 1 }
func (p *fakeProcs) ThawAll() int   { p.mu.Lock(); defer p.mu.Unlock(); p.thawed++; return 1 }
func (p *fakeProcs) counts() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.froze, p.thawed
}

// V0.freeze-all: the owner's freeze holds a message in the conversation, starts
// no agent, says why the thread waits, and the thaw delivers it.
func TestFreezeAllHoldsMessagesUntilTheThaw(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	procs := &fakeProcs{}
	h.e.FreezeAllDeps = FreezeAllDeps{Procs: procs}
	if r := h.cmd(hostkinds.KindFreezeAllSet, "", core.Args{"on": true}); !r.OK {
		t.Fatalf("freeze: %+v", r)
	}
	if st := h.e.FreezeAll(); !st.On || st.Since == nil {
		t.Fatalf("state %+v", st)
	}
	if f, _ := procs.counts(); f != 1 {
		t.Fatalf("the processes froze %d times", f)
	}
	id := h.create("hello there")
	th := h.wait(id, "the freeze's wait line", func(t core.Thread, _ core.Attention) bool {
		return t.MachineWait != nil && t.MachineWait.Why == agent.FreezeWhy
	})
	if th.SessionID != "" || h.m.Live(id) {
		t.Fatalf("an agent started during the freeze: %+v", th)
	}
	if !hasEvent(h.events(id), "user", "hello there") {
		t.Fatal("the held message is not in the conversation")
	}
	h.e.Tick() // the tick freezes what started since
	if f, _ := procs.counts(); f != 2 {
		t.Fatalf("the tick froze %d times", f)
	}
	time.Sleep(200 * time.Millisecond)
	if h.m.Live(id) {
		t.Fatal("an agent started during the freeze")
	}

	if r := h.cmd(hostkinds.KindFreezeAllSet, "", core.Args{"on": false}); !r.OK {
		t.Fatalf("thaw: %+v", r)
	}
	if _, th := procs.counts(); th != 1 {
		t.Fatalf("the processes thawed %d times", th)
	}
	done := h.wait(id, "done", state(core.Done))
	if done.Summary != "echo: hello there" || done.MachineWait != nil {
		t.Fatalf("after the thaw: %+v", done)
	}
}

// The freeze outlives a restart: the new fyrd freezes again at its start.
func TestFreezeAllOutlivesARestart(t *testing.T) {
	h := newHarness(t, time.Minute)
	if r := h.cmd(hostkinds.KindFreezeAllSet, "", core.Args{"on": true}); !r.OK {
		t.Fatalf("freeze: %+v", r)
	}
	h2 := startHarness(t, h.dir, h.db, time.Minute)
	procs := &fakeProcs{}
	h2.e.FreezeAllDeps = FreezeAllDeps{Procs: procs}
	if !h2.e.FreezeAll().On {
		t.Fatal("the freeze did not outlive the restart")
	}
	h2.e.ResumeFreezeAll()
	if f, _ := procs.counts(); f != 1 || !h2.m.Frozen() {
		t.Fatalf("at the start: froze %d, agents held %t", f, h2.m.Frozen())
	}
}

// Nothing automatic moves on asks while the freeze holds: an agent's deploy
// ask waits, and runs by the auto-deploy setting after the thaw.
func TestFreezeAllHoldsAutoDeploy(t *testing.T) {
	h := newHarness(t, time.Minute)
	g := &gate{}
	h.e.DeployGate = g.check
	guardDeps(t, h.e)
	id := h.create("x")
	h.wait(id, "done", state(core.Done))
	if r := h.cmd(hostkinds.KindFreezeAllSet, "", core.Args{"on": true}); !r.OK {
		t.Fatalf("freeze: %+v", r)
	}
	askDeployTool(t, h, id, "/src/fyr")
	h.e.AutoDeploySweep()
	time.Sleep(150 * time.Millisecond)
	if len(deployCalls(h)) != 0 || g.calls() != 0 {
		t.Fatalf("auto-deploy ran during the freeze: %d deploys, gate %d", len(deployCalls(h)), g.calls())
	}
	h.e.TrainOnce(context.Background()) // returns at once
	if r := h.cmd(hostkinds.KindFreezeAllSet, "", core.Args{"on": false}); !r.OK {
		t.Fatalf("thaw: %+v", r)
	}
	eventually(t, "the deploy that waited ran", func() bool { return len(deployCalls(h)) == 1 })
	if r := h.cmd(hostkinds.KindFreezeAllSet, "", core.Args{"on": "yes"}); r.OK || !strings.Contains(r.Error, "on must be") {
		t.Fatalf("a bad argument: %+v", r)
	}
}

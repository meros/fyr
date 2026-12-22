package agent

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

type lostHost struct {
	stubHost
	lost  chan core.ProcessLostArgs
	taken chan struct{}
}

func (h lostHost) Apply(in core.Input) (any, error) {
	switch a := in.Args.(type) {
	case core.ProcessLostArgs:
		h.lost <- a
	case core.FeedTake:
		if a.At == core.AtIdle {
			h.taken <- struct{}{}
		}
	}
	return nil, nil
}

// V0.goal-rules: from the moment fyrd begins to stop, before StopAll, an
// agent that dies is the shutdown's, and a notice waits in the queue for the
// next fyrd instead of starting an agent.
func TestClosingMarksALostProcessAndKeepsNotices(t *testing.T) {
	t.Parallel()
	for _, closing := range []bool{false, true} {
		h := lostHost{stubHost: stubHost{cwd: t.TempDir()}, lost: make(chan core.ProcessLostArgs, 1), taken: make(chan struct{}, 8)}
		sent := make(chan *stubSession, 1)
		a := &stubAdapter{onSend: func(s *stubSession, _, uuid string) { s.emit(lifecycle(uuid, "started")); sent <- s }}
		m := New(h, Config{
			Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
			Adapters: map[string]cli.Adapter{"stub": a},
			Prompt:   "-",
		})
		t.Cleanup(m.StopAll)
		if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{Text: "hi"}}); err != nil {
			t.Fatal(err)
		}
		if closing {
			m.Closing()
		}
		(<-sent).Close()
		select {
		case got := <-h.lost:
			if got.HostStopping != closing {
				t.Fatalf("closing %v: HostStopping %v", closing, got.HostStopping)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the lost process was never observed")
		}
		if err := m.feed("t2"); err != nil { // an idle thread without a process
			t.Fatal(err)
		}
		if took := len(h.taken) > 0; took == closing {
			t.Fatalf("closing %v: took the notices: %v", closing, took)
		}
	}
}

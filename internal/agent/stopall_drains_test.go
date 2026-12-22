package agent

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// heldHost holds the run's end in Apply until release closes, as a loaded
// host's slow apply and publish do.
type heldHost struct {
	stubHost
	entered chan struct{}
	release chan struct{}
}

func (h heldHost) Apply(in core.Input) (any, error) {
	if in.Kind == core.KindRunEnded {
		close(h.entered)
		<-h.release
	}
	return nil, nil
}

// V0.stopall-drains: StopAll returns only once the reader of each process
// it ended has landed what the process said last. Before, it returned when
// the process was done while the run's end was still being applied, and
// the clients got that thread frame after a caller had moved on.
func TestStopAllWaitsForTheReader(t *testing.T) {
	t.Parallel()
	h := heldHost{stubHost: stubHost{cwd: t.TempDir()}, entered: make(chan struct{}), release: make(chan struct{})}
	a := &stubAdapter{onSend: func(s *stubSession, _, _ string) { go s.emit(resultMsg("done")) }}
	m := New(h, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{Text: "hi"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the run's end was never applied")
	}
	stopped := make(chan struct{})
	go func() { m.StopAll(); close(stopped) }()
	// A negative check: a slow host can only make it pass, never fail.
	select {
	case <-stopped:
		t.Fatal("StopAll returned while the run's end was still being applied")
	case <-time.After(200 * time.Millisecond):
	}
	close(h.release)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("StopAll did not return once the reader was done")
	}
}

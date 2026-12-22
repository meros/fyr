// SPEC 0.5 V0.147: the job tracker calls nothing out of itself under its
// lock, and GET /api/load answers while the pool or the tracker is busy.
package hostload

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

func TestV147LoadAnswersWhileThePoolAndTheTrackerAreBusy(t *testing.T) {
	t.Parallel()
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "1.00 2.00 3.00 1/10 1\n")
	p := slots.New(1)
	j := &cgroup.Jobs{}
	s := &Sampler{Proc: proc, Cores: 4, Slots: p, Jobs: j}
	p.Acquire("t_a", resource.Test)
	j.Saw("t_a", "make test")
	j.Tick(nil, nil, p.Snapshot(), nil, nil, time.Now())
	if l := s.Get(); len(l.Slots.Held) != 1 {
		t.Fatalf("%+v", l.Slots)
	}
	// Admission runs under the pool's lock; one that hangs holds it.
	block, entered := make(chan struct{}), make(chan struct{})
	p.Admit = func(resource.Holder, []resource.Holder) (bool, string, string) {
		close(entered)
		<-block
		return false, "x", ""
	}
	go p.Acquire("t_b", resource.Test)
	<-entered
	release := j.HoldLock() // and the tracker's lock is held too
	within(t, 2*time.Second, "GET /api/load", func() {
		l := s.Get()
		if l.Slots == nil || len(l.Slots.Held) != 1 || l.Slots.Held[0].Owner != "t_a" {
			t.Errorf("not the last snapshot: %+v", l.Slots)
		}
	})
	within(t, 2*time.Second, "Signals", func() { s.Signals() })
	release()
	close(block)
}

package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// V0.153: under pressure a start waits past InitTimeout, but only
// PressureMaxWait more; the error it then ends with is one startOrWait
// tries again. The CLI never answers, so no time here can be too short.
func TestInitializeGivesUpUnderPressure(t *testing.T) {
	t.Parallel()
	a := &stubAdapter{gate: make(chan struct{})}
	m := New(stubHost{cwd: t.TempDir()}, Config{
		InitTimeout:     10 * time.Millisecond,
		PressureMaxWait: 100 * time.Millisecond,
		Pressure:        func() (bool, string) { return true, "memory pressure" },
	})
	t.Cleanup(m.StopAll)
	start := time.Now()
	_, err := m.initialize(context.Background(), "t1", &stubSession{a: a}, cli.Checkpoints{})
	if !errors.Is(err, context.DeadlineExceeded) || !resourceErr(err) {
		t.Fatalf("err %v, want a deadline that is tried again", err)
	}
	if d := time.Since(start); d < 110*time.Millisecond {
		t.Fatalf("gave up after %s: the pressure wait was not kept", d)
	}
}

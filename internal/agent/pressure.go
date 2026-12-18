package agent

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/runner"
)

// SPEC 0.5 V0.153: a thrashing host makes everything slow, a CLI's start and
// its answers included. Killing a CLI for being slow then and starting it
// again only adds work to the same thrash (17 Nov, 14:04–14:11: two starts
// killed at the 60 s initialize deadline while memory PSI full avg60 was
// 22 %). While the host is under pressure Fyr waits, says so, and kills
// nothing for slowness.

// SetPressure sets Config.Pressure after New (the sampler comes later).
func (m *Manager) SetPressure(f func() (bool, string)) {
	m.mu.Lock()
	m.cfg.Pressure = f
	m.mu.Unlock()
}

// pressured says whether the host thrashes now, and why. Not under m.mu.
func (m *Manager) pressured() (bool, string) {
	if m.holding() { // V0.freeze-all: the owner froze the work
		return true, "the owner's freeze"
	}
	m.mu.Lock()
	f := m.cfg.Pressure
	m.mu.Unlock()
	if f == nil {
		return false, ""
	}
	return f()
}

// poll is how often a wait looks at the pressure again.
func (m *Manager) poll() time.Duration {
	d := m.cfg.InitTimeout / 4
	if d > time.Second {
		d = time.Second
	}
	if d < 20*time.Millisecond {
		d = 20 * time.Millisecond
	}
	return d
}

// initialize asks the CLI to start. Past InitTimeout it gives up only on
// a calm host; under pressure it waits on, up to PressureMaxWait more, and
// the thread says it waits for the machine. Cancelling parent (V0.stop-while-starting)
// or closing m.quit aborts it at once.
func (m *Manager) initialize(parent context.Context, threadID string, c cli.Session, cp cli.Checkpoints) (cli.Msg, error) {
	ctx, cancel := context.WithTimeout(parent, m.cfg.InitTimeout+m.cfg.PressureMaxWait)
	defer cancel()
	done, exited := make(chan struct{}), make(chan struct{})
	var waited, stuck atomic.Bool
	go func() {
		defer close(exited)
		t := time.NewTimer(m.cfg.InitTimeout)
		defer t.Stop()
		select {
		case <-done:
			return
		case <-parent.Done():
			return
		case <-m.quit:
			cancel()
			return
		case <-t.C:
		}
		for {
			ok, why := m.pressured()
			if !ok {
				stuck.Store(true)
				cancel() // a calm host: the CLI is stuck, not slow
				return
			}
			if !waited.Swap(true) {
				log.Printf("thread %s: the agent starts slowly under %s; waiting", threadID, why)
			}
			m.observe(threadID, core.KindMachineWait, core.MachineWaitArgs{Why: why})
			select {
			case <-done:
				return
			case <-parent.Done():
				return
			case <-m.quit:
				cancel()
				return
			case <-time.After(m.poll()):
			}
		}
	}()
	answer, err := c.Initialize(ctx, cp)
	close(done)
	<-exited
	if waited.Load() {
		m.observe(threadID, core.KindMachineWait, core.MachineWaitArgs{})
	}
	if stuck.Load() && parent.Err() == nil && errors.Is(err, context.Canceled) {
		err = context.DeadlineExceeded // the deadline it always was
	}
	return answer, err
}

// startOrWait starts the thread's process; a start that fails for want of
// resources while the host is under pressure is tried again with backoff,
// up to PressureMaxWait, the thread saying it waits for the machine. A
// session the CLI no longer has starts fresh (V0.session-gone).
func (m *Manager) startOrWait(ctx context.Context, threadID string, o *as) (*session, error) {
	s, err := m.start(ctx, threadID, o)
	if err == nil || o != nil {
		return s, err
	}
	select {
	case <-m.quit:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	if m.sessionGone(threadID, err) {
		return m.startFresh(ctx, threadID, err)
	}
	deadline := time.Now().Add(m.cfg.PressureMaxWait)
	back := m.cfg.InitTimeout / 2
	waited := false
	for err != nil && resourceErr(err) && time.Now().Before(deadline) {
		ok, why := m.pressured()
		if !ok {
			break
		}
		waited = true
		log.Printf("thread %s: the agent did not start under %s (%v); trying again in %s", threadID, why, err, back)
		m.observe(threadID, core.KindMachineWait, core.MachineWaitArgs{Why: why})
		select {
		case <-time.After(back):
		case <-m.quit: // shutting down: no further tries
			return s, err
		case <-ctx.Done(): // V0.stop-while-starting: owner pressed Stop
			if waited {
				m.observe(threadID, core.KindMachineWait, core.MachineWaitArgs{})
			}
			return nil, ctx.Err()
		}
		if back *= 2; back > 2*time.Minute {
			back = 2 * time.Minute
		}
		s, err = m.start(ctx, threadID, o)
		if ctx.Err() != nil {
			break
		}
	}
	if waited {
		m.observe(threadID, core.KindMachineWait, core.MachineWaitArgs{})
	}
	return s, err
}

// resourceErr says whether a start failed for want of the machine's
// resources, the only failure that waiting for the machine can mend
// (V0.session-gone): the initialize deadline, a process killed by a signal
// (systemd-oomd), a fork the kernel refused. A CLI that exits on its own
// with its own words ("No conversation found", a missing key) or a binary
// that is not there fails the same way however long Fyr waits.
func resourceErr(err error) bool {
	var ex *runner.ExistsError
	if err == nil || errors.As(err, &ex) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, syscall.ENOMEM) || errors.Is(err, syscall.EAGAIN) {
		return true
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrPermission) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, w := range []string{"signal: killed", "signal: terminated", "out of memory", "cannot allocate memory", "resource temporarily unavailable"} {
		if strings.Contains(msg, w) {
			return true
		}
	}
	return false
}

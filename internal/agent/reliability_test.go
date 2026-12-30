package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

type blockingThreadHost struct {
	cwd          string
	onThread     func(id string)
	mu           sync.Mutex
	observations []core.Input
}

func (h *blockingThreadHost) Apply(in core.Input) (any, error) {
	h.mu.Lock()
	h.observations = append(h.observations, in)
	h.mu.Unlock()
	return nil, nil
}

func (h *blockingThreadHost) Thread(id string) (core.Thread, bool) {
	if h.onThread != nil {
		h.onThread(id)
	}
	return core.Thread{ID: id, Profile: "stub", Cwd: h.cwd, SessionID: "s1"}, true
}

func (h *blockingThreadHost) hasKind(kind string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, in := range h.observations {
		if in.Kind == kind {
			return true
		}
	}
	return false
}

// TestPermissionAfterProcessExitDoesNotHang verifies that if the process exits
// while permission() is outside m.mu (inside hasDecision), permission() checks
// session liveness when reacquiring m.mu instead of emitting a phantom
// KindDecisionOpened and blocking forever on <-ch.
func TestPermissionAfterProcessExitDoesNotHang(t *testing.T) {
	t.Parallel()
	inHasDecision := make(chan struct{})
	releaseHasDecision := make(chan struct{})
	var armed atomic.Bool
	h := &blockingThreadHost{
		cwd: t.TempDir(),
		onThread: func(string) {
			if armed.CompareAndSwap(true, false) {
				close(inHasDecision)
				<-releaseHasDecision
			}
		},
	}
	a := &stubAdapter{}
	m := New(h, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	armed.Store(true)
	replyCh := make(chan cli.PermissionReply, 1)
	go func() {
		replyCh <- m.permission(s, cli.PermissionRequest{ID: "req-1", Tool: "Bash", Input: map[string]any{"command": "echo hi"}})
	}()

	select {
	case <-inHasDecision:
	case <-time.After(2 * time.Second):
		t.Fatal("permission did not reach hasDecision")
	}

	// Process exits while permission() is outside m.mu.
	s.c.Kill()
	select {
	case <-s.gone:
	case <-time.After(2 * time.Second):
		t.Fatal("session reader did not finish")
	}

	close(releaseHasDecision)

	select {
	case rep := <-replyCh:
		if rep.Allow {
			t.Fatal("expected Deny after process exit")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("permission() hung forever after process exit")
	}

	if h.hasKind(core.KindDecisionOpened) {
		t.Fatal("phantom KindDecisionOpened was emitted after process exit")
	}
	m.mu.Lock()
	asks := len(s.asks)
	m.mu.Unlock()
	if asks != 0 {
		t.Fatalf("s.asks has %d leaked entries after exit", asks)
	}
}

// TestExitUnresponsiveNoRace checks that reading s.unresponsive during read()
// teardown is synchronized with watchdog markUnresponsive / heard.
func TestExitUnresponsiveNoRace(t *testing.T) {
	t.Parallel()
	for iter := 0; iter < 50; iter++ {
		a := &stubAdapter{}
		m := stubManager(t, a)
		s, err := m.ensure("t1")
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			m.markUnresponsive(s, "slow")
		}()
		go func() {
			defer wg.Done()
			s.c.Kill()
		}()
		wg.Wait()
		<-s.gone
	}
}

type failingInitAdapter struct {
	stubAdapter
	initErr error
	sendErr error
}

func (a *failingInitAdapter) Start(l cli.Launch, _ cli.Handlers) (cli.Session, error) {
	a.starts.Add(1)
	s := &failingStubSession{
		stubSession: stubSession{a: &a.stubAdapter, model: l.Model, out: make(chan cli.Batch, 64), done: make(chan struct{})},
		initErr:     a.initErr,
		sendErr:     a.sendErr,
	}
	return s, nil
}

type failingStubSession struct {
	stubSession
	initErr error
	sendErr error
}

func (s *failingStubSession) Initialize(ctx context.Context, cp cli.Checkpoints) (cli.Msg, error) {
	if s.initErr != nil {
		return nil, s.initErr
	}
	return s.stubSession.Initialize(ctx, cp)
}

func (s *failingStubSession) SendUser(content []cli.Msg, uuid string) error {
	if s.sendErr != nil {
		return s.sendErr
	}
	return s.stubSession.SendUser(content, uuid)
}

// TestStartInitFailClosesLog verifies s.log is closed when Initialize fails.
func TestStartInitFailClosesLog(t *testing.T) {
	t.Parallel()
	logDir := t.TempDir()
	a := &failingInitAdapter{initErr: errors.New("init boom")}
	m := New(stubHost{cwd: t.TempDir()}, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		LogDir:   logDir,
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	if _, err := m.ensure("t-fdleak"); err == nil {
		t.Fatal("expected initialize failure")
	}
	want := filepath.Join(logDir, "t-fdleak.log")
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("cannot inspect /proc/self/fd")
	}
	for _, fd := range fds {
		target, err := os.Readlink(filepath.Join("/proc/self/fd", fd.Name()))
		if err == nil && target == want {
			t.Fatalf("leaked open file descriptor %s -> %s after Initialize failure", fd.Name(), target)
		}
	}
}

// TestDeliverRollbackAndSentAtCleanup verifies deliver() rolls back s.live,
// s.out, and s.sentAt if SendUser returns an error without killing the process,
// and delivered() deletes s.sentAt on completion/cancel.
func TestDeliverRollbackAndSentAtCleanup(t *testing.T) {
	t.Parallel()
	a := &failingInitAdapter{sendErr: errors.New("write rejected")}
	m := New(stubHost{cwd: t.TempDir()}, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m-fail", Text: "hi"}}); err == nil {
		t.Fatal("expected SendUser error")
	}
	m.mu.Lock()
	s := m.sessions["t1"]
	live := s.live
	outLen := len(s.out)
	sentAtLen := len(s.sentAt)
	m.mu.Unlock()
	if live || outLen != 0 || sentAtLen != 0 {
		t.Fatalf("after failed SendUser: live=%v out=%d sentAt=%d, want false/0/0", live, outLen, sentAtLen)
	}

	// Verify delivered() clears sentAt on read and cancelled.
	m.mu.Lock()
	s.out["m-ok"] = "sent"
	s.sentAt["m-ok"] = time.Now()
	s.out["m-cancel"] = "queued"
	s.sentAt["m-cancel"] = time.Now()
	m.mu.Unlock()

	m.delivered(s, "m-ok", "read")
	m.delivered(s, "m-cancel", "cancelled")

	m.mu.Lock()
	remOut := len(s.out)
	remSentAt := len(s.sentAt)
	m.mu.Unlock()
	if remOut != 0 || remSentAt != 0 {
		t.Fatalf("after delivered: out=%d sentAt=%d, want 0/0", remOut, remSentAt)
	}
}

// TestStopAllDrainsInFlightStarts verifies StopAll cancels and drains in-flight
// ensureAs calls and never leaves an orphan session running after StopAll returns.
func TestStopAllDrainsInFlightStarts(t *testing.T) {
	t.Parallel()
	a := &stubAdapter{gate: make(chan struct{})}
	m := New(stubHost{cwd: t.TempDir()}, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})

	errCh := make(chan error, 1)
	go func() {
		_, err := m.ensure("t1")
		errCh <- err
	}()
	if !waitFor(2*time.Second, func() bool { return a.starts.Load() == 1 }) {
		t.Fatal("ensure did not start process")
	}

	// StopAll while Initialize is blocked on a.gate.
	stopped := make(chan struct{})
	go func() {
		m.StopAll()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		close(a.gate)
		t.Fatal("StopAll blocked on in-flight Initialize")
	}

	// Even if the gate opens now, no session may appear in m.sessions.
	close(a.gate)
	if err := <-errCh; err == nil {
		t.Fatal("ensure succeeded despite StopAll")
	}
	m.mu.Lock()
	nsess := len(m.sessions)
	nstart := len(m.starting)
	m.mu.Unlock()
	if nsess != 0 || nstart != 0 || a.running() != 0 {
		t.Fatalf("post-StopAll state: sessions=%d starting=%d running=%d, want 0/0/0", nsess, nstart, a.running())
	}
}

// TestWatchdogTimersStoppedOnExit verifies that watchSilence, ack timer,
// refresh-after-background timer, and idle timer are all stopped when the
// session exits so no post-exit timer fires or pins a dead *session.
func TestWatchdogTimersStoppedOnExit(t *testing.T) {
	t.Parallel()
	h := &blockingThreadHost{cwd: t.TempDir()}
	a := &stubAdapter{}
	m := New(h, Config{
		Profile:     func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters:    map[string]cli.Adapter{"stub": a},
		Prompt:      "-",
		SilentAfter: 50 * time.Millisecond,
		AckTimeout:  50 * time.Millisecond,
		IdleStop:    50 * time.Millisecond,
	})
	t.Cleanup(m.StopAll)

	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s.lifecycle = true
	s.refresh = true
	m.mu.Unlock()
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hi"}}); err != nil {
		t.Fatal(err)
	}
	// Arm idle and background refresh timers too.
	m.mu.Lock()
	s.live = false
	delete(s.out, "m1")
	m.mu.Unlock()
	m.backgroundChanged(s, map[string]bool{})

	m.mu.Lock()
	armedBefore := len(s.afterTimers)
	m.mu.Unlock()
	if armedBefore == 0 {
		t.Fatal("expected session timers to be armed before exit")
	}

	s.c.Kill()
	select {
	case <-s.gone:
	case <-time.After(2 * time.Second):
		t.Fatal("session reader did not finish")
	}

	m.mu.Lock()
	rem := len(s.afterTimers)
	closed := s.closed
	m.mu.Unlock()
	if !closed || rem != 0 {
		t.Fatalf("after exit: closed=%v afterTimers=%d, want true/0", closed, rem)
	}
}

// TestRestartRearmUnderPressureChecksLiveness verifies that if a session
// recovers (heard) while markUnresponsive's auto-restart callback is inside
// m.pressured(), it does not re-arm s.restartAt.
func TestRestartRearmUnderPressureChecksLiveness(t *testing.T) {
	t.Parallel()
	inPressure := make(chan struct{})
	releasePressure := make(chan struct{})
	var armed atomic.Bool

	a := &stubAdapter{}
	m := New(stubHost{cwd: t.TempDir()}, Config{
		Profile:      func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters:     map[string]cli.Adapter{"stub": a},
		Prompt:       "-",
		RestartAfter: 15 * time.Millisecond,
		Pressure: func() (bool, string) {
			if armed.CompareAndSwap(true, false) {
				close(inPressure)
				<-releasePressure
			}
			return true, "memory stall"
		},
	})
	t.Cleanup(m.StopAll)

	s, err := m.ensure("t1")
	if err != nil {
		t.Fatal(err)
	}
	armed.Store(true)
	m.markUnresponsive(s, "silent")

	select {
	case <-inPressure:
	case <-time.After(2 * time.Second):
		t.Fatal("auto-restart timer did not enter Pressure()")
	}

	// Session becomes responsive again while Pressure() is blocked.
	m.heard(s)
	close(releasePressure)
	time.Sleep(40 * time.Millisecond)

	m.mu.Lock()
	unresp := s.unresponsive
	restartAt := s.restartAt
	m.mu.Unlock()
	if unresp || restartAt != nil {
		t.Fatalf("after recovery during Pressure(): unresponsive=%v restartAt=%v, want false/nil", unresp, restartAt)
	}
}

type slowCloseAdapter struct {
	stubAdapter
	kills sync.WaitGroup // the kills still to come; Kill returns when all came
}

func (a *slowCloseAdapter) Start(l cli.Launch, _ cli.Handlers) (cli.Session, error) {
	a.starts.Add(1)
	return &slowCloseSession{
		stubSession: stubSession{a: &a.stubAdapter, model: l.Model, out: make(chan cli.Batch, 64), done: make(chan struct{})},
		kills:       &a.kills,
	}, nil
}

type slowCloseSession struct {
	stubSession
	kills *sync.WaitGroup
}

// Close intentionally ignores input close so Stop must wait for stopGrace and then Kill.
func (s *slowCloseSession) Close() error { return nil }

// Kill returns once every session is being killed.
func (s *slowCloseSession) Kill() {
	s.kills.Done()
	s.kills.Wait()
	s.stubSession.Close()
}

// TestStopAllParallel verifies StopAll stops multiple unresponsive sessions
// concurrently rather than sequentially summing their stopGrace timeouts: no
// Kill returns before all four were called, so one after another never ends.
// No clock says how fast it must be (V0.agent-test-hang-limits).
func TestStopAllParallel(t *testing.T) {
	t.Parallel()
	a := &slowCloseAdapter{}
	m := New(stubHost{cwd: t.TempDir()}, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	m.stopTimeout = 10 * time.Millisecond

	ids := []string{"t1", "t2", "t3", "t4"}
	a.kills.Add(len(ids))
	for _, id := range ids {
		if _, err := m.ensure(id); err != nil {
			t.Fatal(err)
		}
	}

	stopped := make(chan struct{})
	go func() { m.StopAll(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(time.Minute): // hung, not slow
		t.Fatal("StopAll did not return: it waits for one session before it stops the next")
	}
}

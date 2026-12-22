package agent

import (
	"context"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

type recordingHost struct {
	cwd          string
	onApply      func(in core.Input)
	mu           sync.Mutex
	observations []core.Input
}

func (h *recordingHost) Apply(in core.Input) (any, error) {
	h.mu.Lock()
	h.observations = append(h.observations, in)
	cb := h.onApply
	h.mu.Unlock()
	if cb != nil {
		cb(in)
	}
	return nil, nil
}

func (h *recordingHost) Thread(id string) (core.Thread, bool) {
	return core.Thread{ID: id, Profile: "stub", Cwd: h.cwd, SessionID: "s1"}, true
}

func (h *recordingHost) snapshot() []core.Input {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]core.Input, len(h.observations))
	copy(out, h.observations)
	return out
}

func (h *recordingHost) countKind(kind string) int {
	n := 0
	for _, in := range h.snapshot() {
		if in.Kind == kind {
			n++
		}
	}
	return n
}

func (h *recordingHost) hasCancelledMsg(id string) bool {
	for _, in := range h.snapshot() {
		if in.Kind == core.KindMessageState {
			if a, ok := in.Args.(core.MessageStateArgs); ok && a.ID == id && a.State == "cancelled" {
				return true
			}
		}
	}
	return false
}

func (h *recordingHost) runEndedInterrupted() (count int, failed bool) {
	for _, in := range h.snapshot() {
		if in.Kind == core.KindRunEnded {
			if a, ok := in.Args.(core.RunEndedArgs); ok {
				if a.Failure != nil {
					failed = true
				}
				if inter, _ := a.Data["interrupted"].(bool); inter && a.Failure == nil {
					count++
				}
			}
		}
	}
	return count, failed
}

// V0.stop-while-starting: Stop during blocked Initialize cancels startup
// immediately without burning a turn, leaking the process or cgroup, or
// turning the Stop into a failure.
func TestStopDuringInitializeCancelsStartCleanly(t *testing.T) {
	t.Parallel()
	var sends atomic.Int32
	a := &stubAdapter{
		gate: make(chan struct{}),
		onSend: func(s *stubSession, text, _ string) {
			sends.Add(1)
			s.emit(resultMsg("echo: " + text))
		},
	}
	cg := &fakeCgroups{refs: map[string]int{}}
	h := &recordingHost{cwd: t.TempDir()}
	m := New(h, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Cgroups:  cg,
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	sendDone := make(chan error, 1)
	go func() {
		sendDone <- m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hello"}})
	}()

	if !waitFor(2*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return a.starts.Load() == 1 && m.starting["t1"] != nil
	}) {
		t.Fatal("start did not enter m.starting")
	}

	if err := m.Do("t1", core.Effect{Kind: core.EffectInterrupt}); err != nil {
		t.Fatalf("doInterrupt: %v", err)
	}

	// Must abort startup immediately without waiting for a.gate to open.
	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("deliver returned error on owner Stop: %v", err)
		}
	case <-time.After(2 * time.Second):
		close(a.gate)
		t.Fatal("deliver did not abort when Stop arrived during Initialize")
	}
	close(a.gate)

	if sends.Load() != 0 {
		t.Fatalf("SendUser was called %d times after Stop during startup", sends.Load())
	}
	if h.countKind(core.KindSendFailed) != 0 {
		t.Fatalf("owner Stop during startup produced KindSendFailed")
	}
	if !h.hasCancelledMsg("m1") {
		t.Fatalf("message m1 was not marked cancelled")
	}
	interCount, failed := h.runEndedInterrupted()
	if interCount != 1 || failed {
		t.Fatalf("run.ended interrupted=%d failed=%v, want 1/false", interCount, failed)
	}
	m.mu.Lock()
	nsess, nstart, ntok := len(m.sessions), len(m.starting), len(m.tokens)
	m.mu.Unlock()
	if nsess != 0 || nstart != 0 || ntok != 0 || a.running() != 0 || cg.held("t1") != 0 {
		t.Fatalf("leaked state after interrupted start: sessions=%d starting=%d tokens=%d running=%d cgroup=%d",
			nsess, nstart, ntok, a.running(), cg.held("t1"))
	}

	// A follow-up send after the interrupted start starts fresh and succeeds.
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m2", Text: "second"}}); err != nil {
		t.Fatalf("follow-up send failed: %v", err)
	}
	if !waitFor(2*time.Second, func() bool { return sends.Load() == 1 }) {
		t.Fatal("follow-up send did not reach adapter")
	}
}

type blockingStartAdapter struct {
	stubAdapter
	inStart   chan struct{}
	unblock   chan struct{}
	startOnce sync.Once
}

func (a *blockingStartAdapter) Start(l cli.Launch, h cli.Handlers) (cli.Session, error) {
	a.startOnce.Do(func() {
		close(a.inStart)
		<-a.unblock
	})
	return a.stubAdapter.Start(l, h)
}

// V0.stop-while-starting: Stop while Adapter.Start itself is blocked aborts
// cleanly once Start returns, killing the spawned process and releasing its cgroup.
func TestStopDuringAdapterStartAbortsCleanly(t *testing.T) {
	t.Parallel()
	var sends atomic.Int32
	a := &blockingStartAdapter{
		stubAdapter: stubAdapter{
			onSend: func(s *stubSession, text, _ string) {
				sends.Add(1)
				s.emit(resultMsg("echo: " + text))
			},
		},
		inStart: make(chan struct{}),
		unblock: make(chan struct{}),
	}
	cg := &fakeCgroups{refs: map[string]int{}}
	h := &recordingHost{cwd: t.TempDir()}
	m := New(h, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Cgroups:  cg,
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	sendDone := make(chan error, 1)
	go func() {
		sendDone <- m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hello"}})
	}()

	select {
	case <-a.inStart:
	case <-time.After(2 * time.Second):
		t.Fatal("Start was not reached")
	}

	if err := m.Do("t1", core.Effect{Kind: core.EffectInterrupt}); err != nil {
		t.Fatalf("doInterrupt: %v", err)
	}
	close(a.unblock)

	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("deliver returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deliver did not finish after Start unblocked")
	}

	if sends.Load() != 0 {
		t.Fatalf("SendUser called %d times after Stop during Start", sends.Load())
	}
	if h.countKind(core.KindSendFailed) != 0 {
		t.Fatal("owner Stop produced KindSendFailed")
	}
	if !h.hasCancelledMsg("m1") {
		t.Fatal("m1 not marked cancelled")
	}
	interCount, failed := h.runEndedInterrupted()
	if interCount != 1 || failed {
		t.Fatalf("run.ended interrupted=%d failed=%v, want 1/false", interCount, failed)
	}
	if a.running() != 0 || cg.held("t1") != 0 {
		t.Fatalf("leaked process/cgroup: running=%d cgroup=%d", a.running(), cg.held("t1"))
	}
}

type failOnceStartAdapter struct {
	stubAdapter
	failed atomic.Bool
}

func (a *failOnceStartAdapter) Start(l cli.Launch, h cli.Handlers) (cli.Session, error) {
	if a.failed.CompareAndSwap(false, true) {
		a.starts.Add(1)
		return nil, syscall.ENOMEM
	}
	return a.stubAdapter.Start(l, h)
}

// V0.stop-while-starting: Stop during pressure retry backoff wakes startOrWait
// immediately, clears MachineWait, and does not retry or fail.
func TestStopDuringPressureBackoffCancelsImmediately(t *testing.T) {
	t.Parallel()
	a := &failOnceStartAdapter{}
	waiting := make(chan struct{})
	var waitOnce sync.Once
	h := &recordingHost{
		cwd: t.TempDir(),
		onApply: func(in core.Input) {
			if in.Kind == core.KindMachineWait {
				if args, ok := in.Args.(core.MachineWaitArgs); ok && args.Why != "" {
					waitOnce.Do(func() { close(waiting) })
				}
			}
		},
	}
	m := New(h, Config{
		Profile:         func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters:        map[string]cli.Adapter{"stub": a},
		Prompt:          "-",
		InitTimeout:     10 * time.Second,
		PressureMaxWait: 30 * time.Second,
		Pressure:        func() (bool, string) { return true, "memory stall" },
	})
	t.Cleanup(m.StopAll)

	sendDone := make(chan error, 1)
	go func() {
		sendDone <- m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hello"}})
	}()

	select {
	case <-waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("startOrWait did not enter pressure backoff")
	}

	if err := m.Do("t1", core.Effect{Kind: core.EffectInterrupt}); err != nil {
		t.Fatalf("doInterrupt: %v", err)
	}

	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("deliver returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deliver did not exit pressure backoff on Stop")
	}

	if a.starts.Load() != 1 {
		t.Fatalf("starts = %d, want 1 (must not retry after Stop)", a.starts.Load())
	}
	if h.countKind(core.KindSendFailed) != 0 {
		t.Fatal("owner Stop during backoff produced KindSendFailed")
	}
	var lastWait *core.MachineWaitArgs
	for _, in := range h.snapshot() {
		if in.Kind == core.KindMachineWait {
			if args, ok := in.Args.(core.MachineWaitArgs); ok {
				cp := args
				lastWait = &cp
			}
		}
	}
	if lastWait == nil || lastWait.Why != "" {
		t.Fatalf("MachineWait was not cleared on Stop: %+v", lastWait)
	}
}

// V0.stop-while-starting: concurrent ensureAs waiters all wake cleanly when
// startup is interrupted, every waiting message is cancelled, and run.ended
// fires once.
func TestStopDuringStartWakesAllWaitersAndEndsOnce(t *testing.T) {
	t.Parallel()
	var sends atomic.Int32
	a := &stubAdapter{
		gate: make(chan struct{}),
		onSend: func(s *stubSession, text, _ string) {
			sends.Add(1)
			s.emit(resultMsg("echo: " + text))
		},
	}
	h := &recordingHost{cwd: t.TempDir()}
	m := New(h, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	done1 := make(chan error, 1)
	done2 := make(chan error, 1)
	go func() {
		done1 <- m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "first"}})
	}()
	if !waitFor(2*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.starting["t1"] != nil
	}) {
		t.Fatal("first send did not enter starting")
	}
	go func() {
		done2 <- m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m2", Text: "second"}})
	}()
	// Wait until m2 has recorded its pending message and is waiting on st.done.
	if !waitFor(2*time.Second, func() bool { return h.countKind(core.KindMessageSent) >= 2 }) {
		t.Fatal("second send did not record pending message")
	}
	time.Sleep(20 * time.Millisecond)

	if err := m.Do("t1", core.Effect{Kind: core.EffectInterrupt}); err != nil {
		t.Fatalf("doInterrupt: %v", err)
	}

	for i, ch := range []chan error{done1, done2} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("deliver %d returned error: %v", i+1, err)
			}
		case <-time.After(2 * time.Second):
			close(a.gate)
			t.Fatalf("deliver %d hung waiting on interrupted start", i+1)
		}
	}
	close(a.gate)

	if sends.Load() != 0 {
		t.Fatalf("SendUser called %d times", sends.Load())
	}
	if !h.hasCancelledMsg("m1") || !h.hasCancelledMsg("m2") {
		t.Fatalf("expected both m1 and m2 cancelled")
	}
	interCount, failed := h.runEndedInterrupted()
	if interCount != 1 || failed {
		t.Fatalf("run.ended interrupted=%d failed=%v, want 1/false", interCount, failed)
	}
}

// V0.stop-while-starting: Stop arriving in the handoff window between
// KindMessageSent(First: true) and SendUser aborts before writing to the CLI.
func TestStopInDeliverHandoffBeforeWriteDoesNotRunTurn(t *testing.T) {
	t.Parallel()
	var sends atomic.Int32
	a := &stubAdapter{
		onSend: func(s *stubSession, text, _ string) {
			sends.Add(1)
			s.emit(resultMsg("echo: " + text))
		},
	}
	inFirstMsg := make(chan struct{})
	releaseFirstMsg := make(chan struct{})
	var hookOnce sync.Once
	h := &recordingHost{
		cwd: t.TempDir(),
		onApply: func(in core.Input) {
			if in.Kind == core.KindMessageSent {
				if args, ok := in.Args.(core.MessageSentArgs); ok && args.First {
					hookOnce.Do(func() {
						close(inFirstMsg)
						<-releaseFirstMsg
					})
				}
			}
		},
	}
	m := New(h, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	sendDone := make(chan error, 1)
	go func() {
		sendDone <- m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "hello"}})
	}()

	select {
	case <-inFirstMsg:
	case <-time.After(2 * time.Second):
		t.Fatal("deliver did not reach KindMessageSent(First: true)")
	}

	if err := m.Do("t1", core.Effect{Kind: core.EffectInterrupt}); err != nil {
		t.Fatalf("doInterrupt: %v", err)
	}
	close(releaseFirstMsg)

	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("deliver returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deliver did not finish")
	}

	if sends.Load() != 0 {
		t.Fatalf("SendUser called %d times despite Stop before write", sends.Load())
	}
	if !h.hasCancelledMsg("m1") {
		t.Fatal("m1 not marked cancelled")
	}
	interCount, failed := h.runEndedInterrupted()
	if interCount != 1 || failed {
		t.Fatalf("run.ended interrupted=%d failed=%v, want 1/false", interCount, failed)
	}

	// A follow-up message on the same idle session still runs normally.
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m2", Text: "after"}}); err != nil {
		t.Fatalf("follow-up send: %v", err)
	}
	if !waitFor(2*time.Second, func() bool { return sends.Load() == 1 }) {
		t.Fatal("follow-up send did not run")
	}
}

var _ context.Context // keep context import used if needed

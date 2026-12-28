package agent

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/agycli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/runner"
)

type fakeHost struct{ th core.Thread }

func (f fakeHost) Apply(core.Input) (any, error)     { return nil, nil }
func (f fakeHost) Thread(string) (core.Thread, bool) { return f.th, true }

func TestAgyAdapterSystemModelAndHandoverPlan(t *testing.T) {
	t.Parallel()
	gdir := filepath.Join(t.TempDir(), ".gemini")
	convDir := filepath.Join(gdir, "antigravity-cli", "conversations")
	os.MkdirAll(convDir, 0o700)
	os.WriteFile(filepath.Join(convDir, "s-agy.db"), []byte("db"), 0o600)

	agyProf := provider.Profile{
		ID: "agy", Name: "Antigravity", CLI: agycli.ID, Binary: "agy",
		Auth:   cli.Auth{Kind: cli.CLILogin, ConfigDir: gdir},
		Models: []string{"gemini-4-neon", "gemini-3.8-flash"}, DefaultModel: "gemini-4-neon",
	}
	agy2 := provider.Profile{
		ID: "agy2", Name: "Antigravity 2", CLI: agycli.ID, Binary: "agy",
		Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: filepath.Join(t.TempDir(), ".gemini-2")},
	}
	claudeProf := provider.Profile{
		ID: "claude", Name: "Claude", CLI: "claude", Binary: "claude",
	}
	profs := map[string]provider.Profile{"agy": agyProf, "agy2": agy2, "claude": claudeProf}

	m := New(fakeHost{th: core.Thread{ID: "t1", Profile: "agy", SessionID: "s-agy", Cwd: "/work"}}, Config{
		Profile: func(id string) provider.Profile { return profs[id] },
	})
	ad, err := m.adapter(agyProf)
	if err != nil || ad.ID() != agycli.ID {
		t.Fatalf("adapter: %v %v", ad, err)
	}
	if got := m.HaikuModel(agyProf); got != "gemini-3.8-flash" {
		t.Fatalf("fast model for agy: %q", got)
	}
	// Same CLI with existing conversation DB → Rung 1 (resume).
	if plan := m.HandoverPlan("t1", "agy2"); plan.Rung != RungResume {
		t.Fatalf("agy->agy handover plan: %+v", plan)
	}
	// Different CLI (agy -> claude) → Rung 2 (adopt).
	if plan := m.HandoverPlan("t1", "claude"); plan.Rung != RungAdopt || plan.Note != "The target runs another CLI" {
		t.Fatalf("agy->claude handover plan: %+v", plan)
	}
}

type recordHost struct {
	mu     sync.Mutex
	th     core.Thread
	inputs []core.Input
	// onApply, when set, sees each input as it is applied.
	onApply func(core.Input)
}

func (h *recordHost) Apply(in core.Input) (any, error) {
	h.mu.Lock()
	h.inputs = append(h.inputs, in)
	f := h.onApply
	h.mu.Unlock()
	if f != nil {
		f(in)
	}
	return nil, nil
}

func (h *recordHost) Thread(id string) (core.Thread, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.th.ID != id {
		return core.Thread{}, false
	}
	return h.th, true
}

func (h *recordHost) snapshot() []core.Input {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]core.Input(nil), h.inputs...)
}

// when a queued message begins a follow-up turn after
// the previous turn's result, command_lifecycle "started" must open the new run
// (KindRunStarted) before marking the message read, even before the model emits
// any assistant text or tool call.
func TestQueuedMessageStartedOpensRun(t *testing.T) {
	t.Parallel()
	host := &recordHost{th: core.Thread{ID: "t1", Profile: "stub", Cwd: t.TempDir(), SessionID: "s1"}}
	a := &stubAdapter{}
	m := New(host, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "first"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m2", Text: "second"}}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s := m.sessions["t1"]
	m.mu.Unlock()
	ss := s.c.(*stubSession)
	ss.emit(
		lifecycle("m1", "started"),
		lifecycle("m2", "queued"),
		resultMsg("first done"),
		lifecycle("m2", "started"),
	)
	if !waitFor(2*time.Second, func() bool {
		for _, in := range host.snapshot() {
			if in.Kind == core.KindMessageState {
				if a, ok := in.Args.(core.MessageStateArgs); ok && a.ID == "m2" && a.State == "read" {
					return true
				}
			}
		}
		return false
	}) {
		t.Fatal("m2 never became read")
	}
	m.mu.Lock()
	live := s.live
	m.mu.Unlock()
	if !live {
		t.Fatal("session should be live after m2 command_lifecycle started")
	}
	inputs := host.snapshot()
	var endIdx, startIdx, readIdx = -1, -1, -1
	for i, in := range inputs {
		switch in.Kind {
		case core.KindRunEnded:
			endIdx = i
		case core.KindRunStarted:
			if endIdx >= 0 && startIdx < 0 {
				startIdx = i
			}
		case core.KindMessageState:
			if a, ok := in.Args.(core.MessageStateArgs); ok && a.ID == "m2" && a.State == "read" {
				readIdx = i
			}
		}
	}
	if endIdx < 0 || startIdx < 0 || readIdx < 0 || !(endIdx < startIdx && startIdx < readIdx) {
		t.Fatalf("expected RunEnded < RunStarted < m2 read, got end=%d start=%d read=%d", endIdx, startIdx, readIdx)
	}
}

type reattachStubAdapter struct {
	stubAdapter
	mu    sync.Mutex
	got   cli.ReattachState
	queue []cli.QueuedMessage
}

func (a *reattachStubAdapter) ID() string { return "reattach-stub" }

func (a *reattachStubAdapter) Reattach(p runner.Pipe, state cli.ReattachState, _ io.Writer, _ cli.Handlers) (cli.Session, error) {
	a.mu.Lock()
	a.got = state
	a.queue = append([]cli.QueuedMessage(nil), state.Queued...)
	a.mu.Unlock()
	s := &reattachStubSession{
		stubSession: stubSession{out: make(chan cli.Batch, 16), done: make(chan struct{})},
		p:           p,
		a:           a,
	}
	// As a real adapter: the session ends when its pipe does (the process
	// exits, or fyrd lets go of it). Without it StopAll waited its whole grace
	// of 5 s for the reader of every adopted session (V0.agent-tests-fast).
	go func() {
		defer s.Close()
		for {
			if _, _, err := p.ReadLine(); err != nil {
				return
			}
		}
	}()
	return s, nil
}

// stopAdopted ends m, which lets go of the adopted process t1-proc, and then
// the process. In this order the process's end is not a crash to m.
func stopAdopted(m *Manager, rc *runner.Client) {
	m.StopAll()
	if c, err := rc.Attach("t1-proc"); err == nil {
		c.Kill()
		c.Forget()
	}
}

type reattachStubSession struct {
	stubSession
	p runner.Pipe
	a *reattachStubAdapter
}

func (s *reattachStubSession) Pipe() runner.Pipe { return s.p }
func (s *reattachStubSession) HandledSeq(int64)  {}
func (s *reattachStubSession) Pid() int          { return s.p.Pid() }

var _ cli.LinkedSession = (*reattachStubSession)(nil)

func (s *reattachStubSession) CancelMessage(_ context.Context, uuid string) (bool, error) {
	s.a.mu.Lock()
	defer s.a.mu.Unlock()
	for i, q := range s.a.queue {
		if q.ID == uuid {
			s.a.queue = append(s.a.queue[:i], s.a.queue[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

// Adopt passes the thread's running flag and queued
// outbox messages into Adapter.Reattach, so a restored queued message can be
// cancelled after a fyrd restart.
func TestAttachPassesQueuedOutboxToReattach(t *testing.T) {
	t.Parallel()
	sock := runner.SocketPath(t.TempDir())
	srv := &runner.Server{Logf: t.Logf}
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	rc := &runner.Client{Path: sock}

	meta, _ := json.Marshal(procMeta{Thread: "t1", CLI: "reattach-stub"})
	conn, err := rc.Spawn(runner.Spawn{
		ID:     "t1-proc",
		Key:    "t1",
		Binary: "/bin/sh",
		Args:   []string{"-c", "read _"},
		Dir:    t.TempDir(),
		Meta:   meta,
	})
	if err != nil {
		t.Fatal(err)
	}
	conn.Detach()

	procs, err := rc.List()
	if err != nil || len(procs) != 1 {
		t.Fatalf("runner list: %+v %v", procs, err)
	}

	ad := &reattachStubAdapter{}
	host := &recordHost{th: core.Thread{
		ID:        "t1",
		Profile:   "p1",
		SessionID: "sess-1",
		Model:     "gemini-4-neon",
		Cwd:       t.TempDir(),
		Conversation: core.Conversation{
			Running: true,
			Outbox: []core.OutMsg{
				{ID: "m-sent", State: "sent", Text: "in-flight"},
				{ID: "m-queued", State: "queued", Text: "follow-up work"},
			},
		},
	}}
	m := New(host, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "reattach-stub"} },
		Adapters: map[string]cli.Adapter{"reattach-stub": ad},
		Runner:   rc,
		Prompt:   "-",
	})
	t.Cleanup(func() { stopAdopted(m, rc) })

	m.Adopt(procs)

	ad.mu.Lock()
	got := ad.got
	ad.mu.Unlock()
	if got.SessionID != "sess-1" || got.Model != "gemini-4-neon" || !got.Running || got.Unsolicited {
		t.Fatalf("unexpected reattach state: %+v", got)
	}
	if len(got.Queued) != 1 || got.Queued[0].ID != "m-queued" {
		t.Fatalf("expected only queued outbox message restored, got %+v", got.Queued)
	}
	if len(got.Queued[0].Content) != 1 || got.Queued[0].Content[0]["text"] != "follow-up work" {
		t.Fatalf("unexpected restored queued content: %+v", got.Queued[0].Content)
	}

	if err := m.Do("t1", core.Effect{Kind: core.EffectCancelMessage, SendFx: &core.SendFx{MessageID: "m-queued"}}); err != nil {
		t.Fatalf("cancel restored queued message failed: %v", err)
	}
	var cancelled bool
	for _, in := range host.snapshot() {
		if in.Kind == core.KindMessageState {
			if a, ok := in.Args.(core.MessageStateArgs); ok && a.ID == "m-queued" && a.State == "cancelled" {
				cancelled = true
			}
		}
	}
	if !cancelled {
		t.Fatal("expected cancelled message.state for m-queued")
	}
}

// the adapter answers Fyr's own MCP tools from the
// launch's allowlist, which is not part of the ACP handshake. A process that
// ran with Fyr's MCP server is adopted with the same allowlist, its server
// name, and its timer policy; one that ran without it is not given Fyr's
// tools it never had.
func TestAttachPassesTheMCPAllowlistToReattach(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		meta  procMeta
		allow bool
	}{
		{"with Fyr's MCP server", procMeta{Thread: "t1", CLI: "reattach-stub", MCP: true}, true},
		{"without it", procMeta{Thread: "t1", CLI: "reattach-stub"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sock := runner.SocketPath(t.TempDir())
			srv := &runner.Server{Logf: t.Logf}
			if err := srv.Listen(sock); err != nil {
				t.Fatal(err)
			}
			go srv.Serve()
			t.Cleanup(func() { srv.Close(time.Second) })
			rc := &runner.Client{Path: sock}

			meta, _ := json.Marshal(tc.meta)
			conn, err := rc.Spawn(runner.Spawn{
				ID: "t1-proc", Key: "t1", Binary: "/bin/sh",
				Args: []string{"-c", "read _"}, Dir: t.TempDir(), Meta: meta,
			})
			if err != nil {
				t.Fatal(err)
			}
			conn.Detach()
			procs, err := rc.List()
			if err != nil || len(procs) != 1 {
				t.Fatalf("runner list: %+v %v", procs, err)
			}
			ad := &reattachStubAdapter{}
			host := &recordHost{th: core.Thread{ID: "t1", Profile: "p1", Cwd: t.TempDir()}}
			m := New(host, Config{
				Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "reattach-stub"} },
				Adapters: map[string]cli.Adapter{"reattach-stub": ad},
				Runner:   rc,
				Prompt:   "-",
			})
			t.Cleanup(func() { stopAdopted(m, rc) })
			m.Adopt(procs)

			ad.mu.Lock()
			got := ad.got
			ad.mu.Unlock()
			hasAllow := len(got.AllowedTools) == 1 && got.AllowedTools[0] == fyrMCPTools
			hasName := len(got.MCPServers) == 1 && got.MCPServers[0]["name"] == fyrMCPName
			hasTimers := len(got.DisallowedTools) > 0
			if hasAllow != tc.allow || hasName != tc.allow || hasTimers != tc.allow {
				t.Fatalf("allow=%v name=%v timers=%v, want %v: %+v", hasAllow, hasName, hasTimers, tc.allow, got)
			}
		})
	}
}

// KindDigest updates Thread.Activity only while a run
// is active, so a late tool_result between runs never leaves stale Activity.
func TestKindDigestActivityRequiresRunning(t *testing.T) {
	t.Parallel()
	idle := &core.Thread{ID: "t1"}
	afterIdle, _, _, err := core.Reduce(idle, &core.View{}, core.Input{
		Source: core.Observer(core.ObsProcess),
		Kind:   core.KindDigest,
		Args:   core.DigestArgs{Activity: "Thinking"},
	}, idle.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if afterIdle.Activity != "" {
		t.Fatalf("idle thread got Activity %q", afterIdle.Activity)
	}

	running := &core.Thread{ID: "t1", Conversation: core.Conversation{Running: true, Activity: "Fyr thread rename"}}
	afterRun, _, _, err := core.Reduce(running, &core.View{}, core.Input{
		Source: core.Observer(core.ObsProcess),
		Kind:   core.KindDigest,
		Args:   core.DigestArgs{Activity: "Thinking"},
	}, running.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if afterRun.Activity != "Thinking" {
		t.Fatalf("running thread Activity = %q, want Thinking", afterRun.Activity)
	}
}

// an unknown CLI id is an error, never claude.
func TestUnknownCLIAdapter(t *testing.T) {
	t.Parallel()
	m := New(fakeHost{}, Config{Profile: func(string) provider.Profile { return provider.Profile{} }})
	if ad, err := m.adapter(provider.Profile{CLI: "acme"}); err == nil {
		t.Fatalf("adapter for an unknown CLI: %v", ad)
	}
	if got := m.HaikuModel(provider.Profile{CLI: "acme", Models: []string{"claude-haiku-5-5"}}); got != "" {
		t.Fatalf("fast model for an unknown CLI: %q", got)
	}
	if ad, err := m.adapter(provider.Profile{}); err != nil || ad.ID() != "claude" {
		t.Fatalf("default adapter: %v %v", ad, err)
	}
}

// Adopt forwards the profile's ConfigDir and the thread's
// running tasks into Adapter.Reattach so agy can resume subagent transcript
// tailing after a fyrd restart.
func TestAttachPassesConfigDirAndRunningTasksToReattach(t *testing.T) {
	t.Parallel()
	sock := runner.SocketPath(t.TempDir())
	srv := &runner.Server{Logf: t.Logf}
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	rc := &runner.Client{Path: sock}

	meta, _ := json.Marshal(procMeta{Thread: "t1", CLI: "reattach-stub"})
	conn, err := rc.Spawn(runner.Spawn{
		ID: "t1-proc", Key: "t1", Binary: "/bin/sh",
		Args: []string{"-c", "read _"}, Dir: t.TempDir(), Meta: meta,
	})
	if err != nil {
		t.Fatal(err)
	}
	conn.Detach()
	procs, err := rc.List()
	if err != nil || len(procs) != 1 {
		t.Fatalf("runner list: %+v %v", procs, err)
	}

	ad := &reattachStubAdapter{}
	host := &recordHost{th: core.Thread{
		ID: "t1", Profile: "agy-prof", SessionID: "sess-1", Cwd: t.TempDir(),
		Conversation: core.Conversation{
			Running:        true,
			RunUnsolicited: true,
			Tasks: []core.Task{
				{ID: "call_run", ToolUseID: "call_run", Type: "local_agent", Description: "Code Reviewer", Status: core.TaskRunning, Background: true},
				{ID: "call_done", ToolUseID: "call_done", Type: "local_agent", Description: "Old Worker", Status: core.TaskCompleted, Background: true},
			},
		},
	}}
	m := New(host, Config{
		Profile: func(id string) provider.Profile {
			return provider.Profile{ID: id, CLI: "reattach-stub", Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "~/.gemini-work"}}
		},
		Adapters: map[string]cli.Adapter{"reattach-stub": ad},
		Runner:   rc,
		Prompt:   "-",
	})
	t.Cleanup(func() { stopAdopted(m, rc) })
	m.Adopt(procs)

	ad.mu.Lock()
	got := ad.got
	ad.mu.Unlock()
	if got.ConfigDir != "~/.gemini-work" {
		t.Fatalf("ConfigDir = %q, want ~/.gemini-work", got.ConfigDir)
	}
	if !got.Running || !got.Unsolicited {
		t.Fatalf("Running=%v Unsolicited=%v, want true/true", got.Running, got.Unsolicited)
	}
	if len(got.Tasks) != 1 || got.Tasks[0].ID != "call_run" || got.Tasks[0].Type != "local_agent" {
		t.Fatalf("Tasks = %+v, want only running call_run", got.Tasks)
	}
}

type reducingHost struct {
	mu     sync.Mutex
	th     *core.Thread
	view   *core.View
	events []core.Event
}

func (h *reducingHost) Apply(in core.Input) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	next, _, res, err := core.Reduce(h.th, h.view, in, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	h.th = next
	h.events = append(h.events, res.Events...)
	return nil, nil
}

func (h *reducingHost) Thread(id string) (core.Thread, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.th.ID != id {
		return core.Thread{}, false
	}
	return *h.th, true
}

func (h *reducingHost) snapshot() (core.Thread, []core.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return *h.th, append([]core.Event(nil), h.events...)
}

// verifies that subagent events emitted by agycli put the
// thread into Waiting ("1 subagent running") after the parent turn ends, log
// child messages with parent_tool_use_id, update task progress/completion, and
// restore background counting when a completed subagent is resumed.
func TestAgySubagentUpdatesThreadTasksAndWaitingState(t *testing.T) {
	t.Parallel()
	host := &reducingHost{
		th:   &core.Thread{ID: "t1", Profile: "stub", Cwd: t.TempDir(), SessionID: "s1"},
		view: &core.View{},
	}
	a := &stubAdapter{}
	m := New(host, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "review"}}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s := m.sessions["t1"]
	m.mu.Unlock()
	ss := s.c.(*stubSession)

	send := func(evs ...cli.Event) {
		ss.out <- cli.Batch{Events: evs}
	}

	// Turn 1 launches subagent and ends while the subagent runs in the background.
	send(
		cli.TurnStarted{},
		cli.Message{Role: cli.Assistant, Blocks: []cli.Block{
			cli.ToolCall{ID: "call_sub1", Name: "Agent", Input: map[string]any{"description": "Code Reviewer", "prompt": "Review diff", "subagent_type": "self", "run_in_background": true}},
		}},
		cli.Message{Role: cli.User, Blocks: []cli.Block{
			cli.ToolResult{ToolUseID: "call_sub1", Text: ""},
		}},
		cli.TaskChanged{Phase: cli.TaskStarted, Task: cli.Task{ID: "call_sub1", ToolUseID: "call_sub1", Type: "local_agent", Description: "Code Reviewer", Background: true, ToolUses: -1, Tokens: -1}},
		cli.BackgroundTasks{Tasks: []cli.Task{{ID: "call_sub1", ToolUseID: "call_sub1", Type: "local_agent", Description: "Code Reviewer", Background: true, ToolUses: -1, Tokens: -1}}},
		cli.TurnEnded{Reason: "success", Text: "Waiting for reviewer."},
	)

	if !waitFor(2*time.Second, func() bool {
		th, _ := host.snapshot()
		att := core.ComputeWith(&th, &core.View{}, time.Now().UTC(), nil)
		return !th.Running && th.RunningTasks() == 1 && att.State == core.Waiting && att.Reason == "1 subagent running"
	}) {
		th, _ := host.snapshot()
		att := core.ComputeWith(&th, &core.View{}, time.Now().UTC(), nil)
		t.Fatalf("expected Waiting (1 subagent running), got running=%v tasks=%+v att=%+v", th.Running, th.Tasks, att)
	}

	// Child emits a tool call + progress between parent turns; parent must stay non-Running.
	send(
		cli.Message{Role: cli.Assistant, Parent: "call_sub1", Blocks: []cli.Block{
			cli.ToolCall{ID: "call_sub1:sub:1", Name: "Read", Input: map[string]any{"file_path": "/work/a.go"}},
		}},
		cli.TaskChanged{Phase: cli.TaskProgress, Task: cli.Task{ID: "call_sub1", ToolUseID: "call_sub1", Description: "Reading a.go", LastTool: "Read", ToolUses: 1, Tokens: 12000}},
	)
	if !waitFor(2*time.Second, func() bool {
		th, _ := host.snapshot()
		return len(th.Tasks) == 1 && th.Tasks[0].Activity == "Reading a.go" && th.Tasks[0].ToolUses == 1 && th.Tasks[0].Tokens == 12000
	}) {
		th, _ := host.snapshot()
		t.Fatalf("expected updated task progress, got %+v", th.Tasks)
	}
	th, evs := host.snapshot()
	if th.Running {
		t.Fatal("child subagent message must not flip parent thread to Running")
	}
	var sawParented bool
	for _, ev := range evs {
		if d, ok := ev.Data.(map[string]any); ok && ev.Type == "msg" && d["parent_tool_use_id"] == "call_sub1" {
			sawParented = true
		}
	}
	if !sawParented {
		t.Fatal("expected logged msg event carrying parent_tool_use_id=call_sub1")
	}

	// Subagent finishes -> task completed and s.bg drops to 0.
	send(
		cli.TaskChanged{Phase: cli.TaskEnded, Task: cli.Task{ID: "call_sub1", Status: "completed", Summary: "Ready to merge", ToolUses: -1, Tokens: -1}},
		cli.BackgroundTasks{Tasks: nil},
	)
	if !waitFor(2*time.Second, func() bool {
		th, _ := host.snapshot()
		return th.RunningTasks() == 0 && len(th.Tasks) == 1 && th.Tasks[0].Status == core.TaskCompleted && th.Tasks[0].Summary == "Ready to merge"
	}) {
		th, _ := host.snapshot()
		t.Fatalf("expected completed task, got %+v", th.Tasks)
	}

	// Resuming the same subagent via send_message must recount it in s.bg.
	send(
		cli.TaskChanged{Phase: cli.TaskStarted, Task: cli.Task{ID: "call_sub1", ToolUseID: "call_sub1", Type: "local_agent", Description: "Code Reviewer", Background: true, ToolUses: -1, Tokens: -1}},
		cli.BackgroundTasks{Tasks: []cli.Task{{ID: "call_sub1", ToolUseID: "call_sub1", Type: "local_agent", Description: "Code Reviewer", Background: true, ToolUses: -1, Tokens: -1}}},
	)
	if !waitFor(2*time.Second, func() bool {
		th, _ := host.snapshot()
		m.mu.Lock()
		bg := s.bg
		m.mu.Unlock()
		return th.RunningTasks() == 1 && bg == 1
	}) {
		th, _ := host.snapshot()
		m.mu.Lock()
		bg := s.bg
		m.mu.Unlock()
		t.Fatalf("resumed subagent not counted: runningTasks=%d s.bg=%d tasks=%+v", th.RunningTasks(), bg, th.Tasks)
	}
}

// Thread.RunUnsolicited distinguishes CLI-initiated
// reactive wakeups from prompted turns (both first messages and queued prompts)
// and Adopt forwards it into ReattachState.Unsolicited.
func TestRunUnsolicitedTrackedAndPassedToReattach(t *testing.T) {
	t.Parallel()
	host := &reducingHost{
		th:   &core.Thread{ID: "t1", Profile: "stub", Cwd: t.TempDir(), SessionID: "s1"},
		view: &core.View{},
	}
	a := &stubAdapter{}
	m := New(host, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "stub"} },
		Adapters: map[string]cli.Adapter{"stub": a},
		Prompt:   "-",
	})
	t.Cleanup(m.StopAll)

	// 1. Prompted turn (EffectSend): RunUnsolicited must be false.
	if err := m.Do("t1", core.Effect{Kind: core.EffectSend, SendFx: &core.SendFx{MessageID: "m1", Text: "start"}}); err != nil {
		t.Fatal(err)
	}
	th, _ := host.snapshot()
	if !th.Running || th.RunUnsolicited {
		t.Fatalf("prompted turn: Running=%v RunUnsolicited=%v, want true/false", th.Running, th.RunUnsolicited)
	}
	m.mu.Lock()
	s := m.sessions["t1"]
	m.mu.Unlock()
	ss := s.c.(*stubSession)

	// End turn 1, then start queued prompt m2 via Delivery{Started}: still prompted (RunUnsolicited=false).
	ss.out <- cli.Batch{Events: []cli.Event{cli.TurnEnded{Reason: "success"}}}
	if !waitFor(2*time.Second, func() bool { th, _ := host.snapshot(); return !th.Running }) {
		t.Fatal("turn 1 did not end")
	}
	ss.out <- cli.Batch{Events: []cli.Event{
		cli.Delivery{MessageID: "m2", State: cli.Started},
		cli.TurnStarted{},
	}}
	if !waitFor(2*time.Second, func() bool { th, _ := host.snapshot(); return th.Running }) {
		t.Fatal("queued turn did not start")
	}
	th, _ = host.snapshot()
	if th.RunUnsolicited {
		t.Fatalf("queued prompted turn set RunUnsolicited=true")
	}

	// End turn 2, then start an unsolicited reactive wakeup (TurnStarted alone): RunUnsolicited=true.
	ss.out <- cli.Batch{Events: []cli.Event{cli.TurnEnded{Reason: "success"}}}
	if !waitFor(2*time.Second, func() bool { th, _ := host.snapshot(); return !th.Running }) {
		t.Fatal("turn 2 did not end")
	}
	ss.out <- cli.Batch{Events: []cli.Event{cli.TurnStarted{}}}
	if !waitFor(2*time.Second, func() bool { th, _ := host.snapshot(); return th.Running }) {
		t.Fatal("unsolicited turn did not start")
	}
	th, _ = host.snapshot()
	if !th.RunUnsolicited {
		t.Fatalf("reactive wakeup turn did not set RunUnsolicited=true")
	}
}

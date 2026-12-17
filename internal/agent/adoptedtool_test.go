package agent

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/runner"
)

// V0.adopted-open-tool: a fyrd restart in the middle of a long tool call (a
// full test suite) adopted the process with a fresh digest, so the open call
// was forgotten: agent.openTools 0 while the CLI waited on the command. The
// silence watchdog and thread-run-silent-stuck then took the quiet command
// for a deaf turn. The adopted session keeps one open tool, of unknown id,
// until the stream shows it ended.
func TestAdoptedTurnKeepsItsOpenTool(t *testing.T) {
	midCommand := core.Conversation{Running: true, Activity: "Run full make test suite in worktree", ActivityKind: core.ActCommand}
	for _, tc := range []struct {
		name string
		end  cli.Message
	}{
		{"result", result("tu-before-restart", "ok")},
		{"assistant", asst(nil, M{"type": "text", "text": "tests passed"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := adoptRunning(t, midCommand)
			if st := m.Inspect()["t1"]; st.OpenTools != 1 {
				t.Fatalf("adopted mid-command: OpenTools %d, want 1", st.OpenTools)
			}
			// A subagent's result is not the top-level call's.
			m.message(s, msgOf(M{"type": "user", "parent_tool_use_id": "task-1", "message": M{"content": []any{M{"type": "tool_result", "tool_use_id": "sub", "content": "x"}}}}))
			if st := m.Inspect()["t1"]; st.OpenTools != 1 {
				t.Fatalf("after a subagent result: OpenTools %d, want 1", st.OpenTools)
			}
			m.message(s, tc.end)
			if st := m.Inspect()["t1"]; st.OpenTools != 0 {
				t.Fatalf("after the call ended: OpenTools %d, want 0", st.OpenTools)
			}
		})
	}
	t.Run("thinking", func(t *testing.T) {
		m, _ := adoptRunning(t, core.Conversation{Running: true, Activity: "Thinking", ActivityKind: core.ActThinking})
		if st := m.Inspect()["t1"]; st.OpenTools != 0 {
			t.Fatalf("adopted while thinking: OpenTools %d, want 0", st.OpenTools)
		}
	})
	t.Run("idle", func(t *testing.T) {
		m, _ := adoptRunning(t, core.Conversation{ActivityKind: core.ActCommand})
		if st := m.Inspect()["t1"]; st.OpenTools != 0 {
			t.Fatalf("adopted between turns: OpenTools %d, want 0", st.OpenTools)
		}
	})
}

// adoptRunning adopts a runner process for thread t1 in the given run state,
// its last activity 16 minutes ago.
func adoptRunning(t *testing.T, conv core.Conversation) (*Manager, *session) {
	t.Helper()
	sock := runner.SocketPath(t.TempDir())
	srv := &runner.Server{Logf: t.Logf}
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	rc := &runner.Client{Path: sock}
	meta, _ := json.Marshal(procMeta{Thread: "t1", CLI: "reattach-stub"})
	conn, err := rc.Spawn(runner.Spawn{ID: "t1-proc", Key: "t1", Binary: "/bin/sh", Args: []string{"-c", "read _"}, Dir: t.TempDir(), Meta: meta})
	if err != nil {
		t.Fatal(err)
	}
	conn.Detach()
	procs, err := rc.List()
	if err != nil || len(procs) != 1 {
		t.Fatalf("runner list: %+v %v", procs, err)
	}
	host := &recordHost{th: core.Thread{ID: "t1", Profile: "p1", SessionID: "sess-1", Cwd: t.TempDir(),
		Conversation: conv, ActivityAt: time.Now().Add(-16 * time.Minute)}}
	m := New(host, Config{
		Profile:  func(id string) provider.Profile { return provider.Profile{ID: id, CLI: "reattach-stub"} },
		Adapters: map[string]cli.Adapter{"reattach-stub": &reattachStubAdapter{}},
		Runner:   rc,
		Prompt:   "-",
	})
	t.Cleanup(func() {
		if c, err := rc.Attach("t1-proc"); err == nil {
			c.Kill()
			c.Forget()
		}
		m.StopAll()
	})
	m.Adopt(procs)
	m.mu.Lock()
	s := m.sessions["t1"]
	m.mu.Unlock()
	if s == nil {
		t.Fatal("no adopted session")
	}
	return m, s
}

// V0.silent-stuck-result-order: a long command's result is output. The
// read loop applied its digest (which closes the open tool) before it
// stamped the session's last output, so a check that ran in between saw a
// live turn with no open tool and the silence of the whole command:
// thread-run-silent-stuck fired at 16m48s on an agy turn the moment its
// 20-min cargo test returned. Whenever the open tool count drops, the last
// output is already this batch's.
func TestToolResultIsOutputBeforeItClosesTheTool(t *testing.T) {
	m, s := adoptRunning(t, core.Conversation{Running: true, Activity: "cargo test", ActivityKind: core.ActCommand})
	h := m.host.(*recordHost)
	type seen struct {
		open    int
		lastOut time.Time
	}
	got := make(chan seen, 4)
	h.mu.Lock()
	h.onApply = func(in core.Input) {
		if in.Kind == core.KindDigest {
			st := m.Inspect()["t1"]
			got <- seen{st.OpenTools, st.LastOut}
		}
	}
	h.mu.Unlock()
	if st := m.Inspect()["t1"]; st.OpenTools != 1 || time.Since(st.LastOut) < 15*time.Minute {
		t.Fatalf("adopted mid-command: OpenTools %d, silent %s; want 1 open, 16 min silent", st.OpenTools, time.Since(st.LastOut))
	}
	sent := time.Now()
	s.c.(*reattachStubSession).out <- cli.Batch{Seq: 1, Events: []cli.Event{result("tu-cargo-test", "ok")}}
	select {
	case g := <-got:
		if g.open != 0 {
			t.Fatalf("after the result: OpenTools %d, want 0", g.open)
		}
		if g.lastOut.Before(sent) {
			t.Fatalf("the result closed the tool while the last output was still %s old: a live turn read as silent", sent.Sub(g.lastOut).Round(time.Second))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no digest for the result")
	}
}

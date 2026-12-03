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

// V0.bg-reattach-ids: a process adopted after a fyrd restart starts with the
// thread's running tasks as its background count. When one of them ends and
// the CLI sends no new task list, the count must drop with it; it kept
// agent.bg at 1 with the engine at 0 running tasks: thread-phantom-tasks.
func TestReattachedBackgroundCountFollowsEndedTask(t *testing.T) {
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

	host := &recordHost{th: core.Thread{
		ID: "t1", Profile: "p1", SessionID: "sess-1", Cwd: t.TempDir(),
		Conversation: core.Conversation{
			Running: true,
			Tasks: []core.Task{
				{ID: "b1", Status: core.TaskRunning, Background: true},
				{ID: "done", Status: core.TaskCompleted, Background: true},
			},
		},
	}}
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
	bg := func() int { m.mu.Lock(); defer m.mu.Unlock(); return s.bg }
	if bg() != 1 {
		t.Fatalf("adopted bg %d, want 1", bg())
	}
	m.handle(s, map[string]any{"type": "system", "subtype": "task_notification", "task_id": "b1", "status": "completed"})
	if bg() != 0 {
		t.Fatalf("after the adopted task ended: bg %d, want 0", bg())
	}
	if st := m.Inspect()["t1"]; st.BG != 0 {
		t.Fatalf("Inspect BG %d, want 0", st.BG)
	}
}

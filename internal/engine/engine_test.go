package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/attach"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/roothelper"
	rnr "github.com/meros/fyr/internal/runner"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/testkit/fakeclaude"
)

func TestMain(m *testing.M) {
	if os.Getenv("FYR_FAKE_CLAUDE") == "1" {
		fakeclaude.Main()
		os.Exit(0)
	}
	if len(os.Args) == 2 && os.Args[1] == "root-relay" { // a test's RootRelay
		os.Exit(roothelper.Relay(os.NewFile(4, "root helper"), os.Stdin, os.Stdout))
	}
	SerialCheckEveryApply = true
	code := m.Run()
	if missing := unguardedDeps(); code == 0 && len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: V0.182: no guarded test calls %v; call guardDeps in a test that reaches them\n", missing)
		code = 1
	}
	os.Exit(code)
}

type runner struct {
	mu    sync.Mutex
	calls []core.EffectReq
	// deploy, when set, holds each fyr.deploy until a value or a close
	// arrives.
	deploy chan error
}

func (r *runner) Run(_ context.Context, _ string, req core.EffectReq) (string, error) {
	r.mu.Lock()
	r.calls = append(r.calls, req)
	wait := r.deploy
	r.mu.Unlock()
	if wait != nil && req.Action == core.FyrDeploy {
		if err := <-wait; err != nil {
			return "", err
		}
		return "deployed", nil
	}
	return "merged", nil
}

func (r *runner) n() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.calls) }

type harness struct {
	t   *testing.T
	e   *Engine
	m   *agent.Manager
	r   *runner
	dir string
	db  string
	seq int
	att *attach.Store
}

func newHarness(t *testing.T, idle time.Duration) *harness {
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")
	return startHarness(t, dir, db, idle)
}

func startHarness(t *testing.T, dir, db string, idle time.Duration) *harness {
	return startHarnessWith(t, dir, db, idle, nil, nil)
}

// startHarnessWith starts the agents in the runner rc; kept is
// what the runner's list says before Load.
func startHarnessWith(t *testing.T, dir, db string, idle time.Duration, rc *rnr.Client, kept map[string]bool, opts ...func(*agent.Config)) *harness {
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	e := New(st)
	e.Kept = kept
	if err := e.Load(); err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, e: e, r: &runner{}, dir: dir, db: db, att: &attach.Store{Dir: filepath.Join(dir, "attachments")}}
	var m *agent.Manager
	srv := mcp.New(func(tok string) (string, bool) { return m.ThreadForToken(tok) })
	e.Tools(srv)
	hs := httptest.NewServer(srv)
	cfg := agent.Config{
		Profile: func(string) provider.Profile {
			return provider.Profile{ID: "fake", Binary: os.Args[0], Env: []string{"FYR_FAKE_CLAUDE=1"}}
		},
		IdleStop: idle, MCPURL: hs.URL + "/mcp",
		Attachments: h.att.Get, OnCommands: e.SetCommands, Runner: rc,
	}
	for _, o := range opts {
		o(&cfg)
	}
	m = agent.New(e, cfg)
	e.Agents, e.Effects, h.m = m, h.r, m
	e.AttachmentExists = func(id string) bool { _, err := h.att.Get(id); return err == nil }
	guardDeps(t, e)
	t.Cleanup(func() { m.StopAll(); hs.Close(); st.Close() })
	return h
}

func (h *harness) cmd(action, thread string, args core.Args) api.Reply {
	h.seq++
	return h.cmdID(action+"-"+string(rune('a'+h.seq)), action, thread, args)
}

func (h *harness) cmdID(id, action, thread string, args core.Args) api.Reply {
	h.t.Helper()
	return h.e.Command(api.Cmd{CommandID: id, Action: action, ThreadID: thread, Args: args})
}

func (h *harness) create(text string) string {
	h.t.Helper()
	r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": text})
	if !r.OK {
		h.t.Fatalf("create: %+v", r)
	}
	return r.ThreadID
}

// viewOf copies the owner's view of a thread under e.mu: view reads and
// fills e.views, which the engine writes from its effect goroutines.
func (h *harness) viewOf(id string) core.View {
	h.e.mu.Lock()
	defer h.e.mu.Unlock()
	return *h.e.view(id)
}

// hangAfter ends a wait for something that never comes. It is not a budget: a
// wait returns as soon as the state is there, and how long that takes is the
// machine's, not the test's (a run of the fake CLI that takes 0.1 s alone took
// 10 s at a load of ten per core). It stays well under go test's own 10 minutes, so the
// test that hangs is the one that fails, with its state.
const hangAfter = 2 * time.Minute

func (h *harness) wait(id string, what string, ok func(t core.Thread, a core.Attention) bool) core.Thread {
	h.t.Helper()
	deadline := time.Now().Add(hangAfter)
	for time.Now().Before(deadline) {
		t, _ := h.e.Thread(id)
		v := h.viewOf(id)
		if ok(t, core.ComputeWith(&t, &v, time.Now(), nil)) {
			return t
		}
		time.Sleep(20 * time.Millisecond)
	}
	t, _ := h.e.Thread(id)
	b, _ := json.Marshal(t)
	h.t.Fatalf("timeout waiting for %s: %s", what, b)
	return t
}

// runLive: the agent's run is live. A thread whose agent is still starting
// is Working already, so Working is not enough.
func runLive(t core.Thread, _ core.Attention) bool { return t.Running }

func state(s core.State) func(core.Thread, core.Attention) bool {
	return func(_ core.Thread, a core.Attention) bool { return a.State == s }
}

func (h *harness) events(id string) []store.Event {
	evs, err := h.e.Events(id, 0, 1000)
	if err != nil {
		h.t.Fatal(err)
	}
	return evs
}

func hasEvent(evs []store.Event, typ, contains string) bool {
	for _, e := range evs {
		if e.Type == typ && strings.Contains(string(e.Data), contains) {
			return true
		}
	}
	return false
}

// SPEC 6.2: a run goes working → done, with its timeline.
func TestRunLifecycle(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("hello there")
	th := h.wait(id, "done", state(core.Done))
	if th.SessionID == "" || th.Summary != "echo: hello there" || th.Title != "hello there" {
		t.Fatalf("thread %+v", th)
	}
	evs := h.events(id)
	for _, typ := range []string{"user", "run.started", "msg", "run.ended"} {
		if !hasEvent(evs, typ, "") {
			t.Errorf("missing event %s", typ)
		}
	}
	h.cmd("thread.markSeen", id, nil)
	h.wait(id, "seen", state(core.Seen))
}

// SPEC I7: the same command id twice changes state once.
func TestCommandExactlyOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	r1 := h.cmdID("same", "thread.create", "", core.Args{"cwd": h.dir, "text": "x"})
	r2 := h.cmdID("same", "thread.create", "", core.Args{"cwd": h.dir, "text": "x"})
	if r1.ThreadID != r2.ThreadID || len(h.e.Snapshot()) != 1 {
		t.Fatalf("%+v %+v threads=%d", r1, r2, len(h.e.Snapshot()))
	}
}

// SPEC 5.6, 13.2: AskUserQuestion becomes an ask Decision; the answer
// reaches the agent.
func TestAskRoundTrip(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("ask")
	th := h.wait(id, "asking", state(core.Asking))
	d := th.Decisions[0]
	if d.Kind != "ask" || d.Questions[0].Question != "Which colour?" || len(d.Questions[0].Options) != 2 {
		t.Fatalf("decision %+v", d)
	}
	if r := h.cmd("thread.send", id, core.Args{"text": "hi"}); r.OK {
		t.Fatal("send while asking must be refused")
	}
	r := h.cmd("thread.answer", id, core.Args{"decisionId": d.ID, "answers": map[string]any{"Which colour?": "Blue"}})
	if !r.OK {
		t.Fatalf("answer %+v", r)
	}
	th = h.wait(id, "done", state(core.Done))
	if th.Summary != "You chose Blue" {
		t.Fatalf("summary %q", th.Summary)
	}
}

// an interrupt ends the run without a failure.
func TestInterruptIsNotAFailure(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("hang")
	h.wait(id, "working with activity", func(t core.Thread, a core.Attention) bool {
		return a.State == core.Working && t.Activity == "Waiting"
	})
	if r := h.cmd("thread.interrupt", id, nil); !r.OK {
		t.Fatalf("%+v", r)
	}
	th := h.wait(id, "not running", func(t core.Thread, _ core.Attention) bool { return !t.Running })
	if th.Failure != nil {
		t.Fatalf("interrupt became a failure: %+v", th.Failure)
	}
}

// SPEC 3.3: an API error is failed with class api; Retry resumes.
func TestFailureAndRetry(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("fail")
	th := h.wait(id, "failed", state(core.Failed))
	if th.Failure.Class != "api" {
		t.Fatalf("class %q", th.Failure.Class)
	}
	h.cmd("thread.markSeen", id, nil)
	v := h.viewOf(id)
	if a := core.ComputeWith(&th, &v, time.Now(), nil); a.State != core.Failed {
		t.Fatal("a visit hid the failure")
	}
	if r := h.cmd("thread.retry", id, nil); !r.OK {
		t.Fatalf("%+v", r)
	}
	th = h.wait(id, "done after retry", state(core.Done))
	if !strings.HasPrefix(th.Summary, "echo: The last run stopped") {
		t.Fatalf("summary %q", th.Summary)
	}
}

// a crash during a run is failed with class process and the stderr tail.
func TestCrashIsAFailure(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("crash")
	th := h.wait(id, "failed", state(core.Failed))
	if th.Failure.Class != "process" || !strings.Contains(th.Failure.Message, "boom") {
		t.Fatalf("failure %+v", th.Failure)
	}
}

// an idle process stops; the next message resumes the same session.
func TestIdleStopAndResume(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 150*time.Millisecond)
	id := h.create("first")
	th := h.wait(id, "done", state(core.Done))
	sid := th.SessionID
	deadline := time.Now().Add(hangAfter)
	for h.m.Live(id) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if h.m.Live(id) {
		t.Fatal("process did not stop when idle")
	}
	if th.Failure != nil {
		t.Fatal("idle stop became a failure")
	}
	h.cmd("thread.send", id, core.Args{"text": "second"})
	th = h.wait(id, "second done", func(t core.Thread, _ core.Attention) bool { return t.Summary == "echo: second" })
	if th.SessionID != sid || th.Failure != nil {
		t.Fatalf("session %q → %q, failure %v", sid, th.SessionID, th.Failure)
	}
}

// a host restart turns live work into failed/restart.
func TestRestartRecovery(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("hang")
	h.wait(id, "running", runLive)
	h.m.StopAll() // the processes die with the old host…
	h.e.st.Close()
	// …and a new host opens the same database. Its Load runs before any
	// late observation from the old one could matter.
	st, _ := store.Open(h.db)
	defer st.Close()
	e2 := New(st)
	if err := e2.Load(); err != nil {
		t.Fatal(err)
	}
	th, _ := e2.Thread(id)
	if th.Running || th.Failure == nil || (th.Failure.Class != "restart" && th.Failure.Class != "process") {
		t.Fatalf("after restart: running=%v failure=%+v", th.Running, th.Failure)
	}
}

// a restart of fyrd keeps the agent's turn and its open
// question; the next fyrd adopts the process and the answer reaches it.
func TestRunnerKeepsTurnAcrossRestart(t *testing.T) {
	t.Parallel()
	sock := rnr.SocketPath(t.TempDir())
	srv := &rnr.Server{Logf: testLogf(t)}
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	rc := &rnr.Client{Path: sock}
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")

	h := startHarnessWith(t, dir, db, time.Minute, rc, nil)
	id := h.create("approve")
	th := h.wait(id, "asking", state(core.Asking))
	did := th.Decisions[0].ID
	h.m.StopAll() // fyrd stops; the runner keeps the process
	h.e.st.Close()

	procs, err := rc.List()
	if err != nil || len(procs) != 1 || procs[0].Exited {
		t.Fatalf("runner list: %+v %v", procs, err)
	}
	h2 := startHarnessWith(t, dir, db, time.Minute, rc, agent.Kept(procs))
	th2, _ := h2.e.Thread(id)
	if !th2.Running || th2.Failure != nil || len(th2.Decisions) != 1 || th2.Decisions[0].ID != did {
		t.Fatalf("after restart: running=%v failure=%+v decisions=%+v", th2.Running, th2.Failure, th2.Decisions)
	}
	h2.m.Adopt(procs)
	// The runner asks the new fyrd again; the answer goes to the same
	// Decision once the request is back.
	deadline := time.Now().Add(hangAfter)
	for {
		r := h2.cmd("thread.answer", id, core.Args{"decisionId": did, "allow": true})
		if r.OK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("answer: %+v", r)
		}
		time.Sleep(20 * time.Millisecond)
	}
	th2 = h2.wait(id, "done", state(core.Done))
	if th2.Summary != "Permission: allow" || th2.Failure != nil {
		t.Fatalf("summary %q failure %+v", th2.Summary, th2.Failure)
	}
	if n := len(th2.Decisions); n != 0 {
		t.Fatalf("%d decisions left open", n)
	}
}

// a fyrd that did not adopt a kept process (its
// list missed it) never starts a second one: the next send finds the
// runner's process for the thread and links to it.
func TestRunnerNeverStartsASecondProcess(t *testing.T) {
	t.Parallel()
	sock := rnr.SocketPath(t.TempDir())
	srv := &rnr.Server{Logf: testLogf(t)}
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	rc := &rnr.Client{Path: sock}
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")

	h := startHarnessWith(t, dir, db, time.Minute, rc, nil)
	id := h.create("first")
	h.wait(id, "first done", func(t core.Thread, _ core.Attention) bool { return t.Summary == "echo: first" })
	h.m.StopAll()
	h.e.st.Close()
	before, _ := rc.List()

	h2 := startHarnessWith(t, dir, db, time.Minute, rc, nil) // no Adopt
	if r := h2.cmd("thread.send", id, core.Args{"text": "second"}); !r.OK {
		t.Fatalf("send: %+v", r)
	}
	th := h2.wait(id, "second done", func(t core.Thread, _ core.Attention) bool { return t.Summary == "echo: second" })
	after, _ := rc.List()
	if len(before) != 1 || len(after) != 1 || after[0].ID != before[0].ID || th.Failure != nil {
		t.Fatalf("before %+v after %+v failure %+v", before, after, th.Failure)
	}
}

// gh pr create output links the PR.
func TestPRLinkedFromGhPrCreate(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("pr")
	th := h.wait(id, "pr", func(t core.Thread, _ core.Attention) bool { return t.MainPR() != nil })
	if p := th.MainPR(); p.Repo != "acme/app" || p.Number != 42 {
		t.Fatalf("pr %+v", th.MainPR())
	}
}

// SPEC 12.3: the gate hook denies gh pr merge with the redirect.
func TestGateHookDeniesMerge(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("gate")
	th := h.wait(id, "done", state(core.Done))
	if !strings.Contains(th.Summary, "deny") || !strings.Contains(th.Summary, "mcp__fyr__change_request") {
		t.Fatalf("summary %q", th.Summary)
	}
}

// SPEC 5.10: change_request merge on a PR URL → asking → approve runs once → the
// agent gets the result in a new turn.
func TestEffectMergeLoop(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("merge https://github.com/acme/app/pull/42")
	// the ask waits for CI on its head; the owner is not asked yet
	th := h.wait(id, "held and run ended", func(t core.Thread, a core.Attention) bool { return len(t.HeldAsks) == 1 && !t.Running })
	if a := core.ComputeWith(&th, &core.View{}, time.Now(), nil); a.State == core.Asking || len(th.Decisions) != 0 {
		t.Fatalf("asked before CI: %+v", a)
	}
	if !strings.Contains(th.Summary, "tool said: Recorded. Fyr shows it to the owner when CI is green on abc1234") {
		t.Fatalf("the tool did not say the ask waits for CI: %q", th.Summary)
	}
	greenHead(h, id, "https://github.com/acme/app/pull/42", "abc1234def")
	th = h.wait(id, "asking (effect)", func(t core.Thread, a core.Attention) bool { return a.State == core.Asking })
	d := th.Decisions[0]
	if d.Kind != "effect" || d.Effect.Action != "pr.merge" || d.Effect.Args["pr"] != "https://github.com/acme/app/pull/42" {
		t.Fatalf("decision %+v", d)
	}
	r1 := h.cmd("thread.answer", id, core.Args{"decisionId": d.ID, "allow": true})
	r2 := h.cmd("thread.answer", id, core.Args{"decisionId": d.ID, "allow": true})
	if !r1.OK || r2.OK {
		t.Fatalf("first %+v second %+v", r1, r2)
	}
	th = h.wait(id, "agent got the result", func(t core.Thread, _ core.Attention) bool {
		return strings.HasPrefix(t.Summary, "echo: [Fyr] Your change_request pr.merge")
	})
	if h.r.n() != 1 {
		t.Fatalf("runner called %d times", h.r.n())
	}
	if !hasEvent(h.events(id), "effect.result", `"ok":true`) {
		t.Fatal("no effect.result event")
	}
	if !strings.Contains(th.Summary, "succeeded") {
		t.Fatalf("summary %q", th.Summary)
	}
}

// SPEC 5.10: a declined effect is reported to the agent and never runs.
func TestEffectDeclined(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("merge https://github.com/acme/app/pull/7")
	h.wait(id, "held", func(t core.Thread, a core.Attention) bool { return len(t.HeldAsks) == 1 && !t.Running })
	greenHead(h, id, "https://github.com/acme/app/pull/7", "abc1234def")
	th := h.wait(id, "asking", func(t core.Thread, a core.Attention) bool { return a.State == core.Asking && !t.Running })
	h.cmd("thread.answer", id, core.Args{"decisionId": th.Decisions[0].ID, "allow": false})
	th = h.wait(id, "declined delivered", func(t core.Thread, _ core.Attention) bool {
		return strings.Contains(t.Summary, "declined")
	})
	if h.r.n() != 0 {
		t.Fatal("a declined effect ran")
	}
}

// rev increases on every change, also across a restart.
func TestRevIsMonotonic(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("hello")
	h.wait(id, "done", state(core.Done))
	rev := func(e *Engine) int64 {
		for _, d := range e.Snapshot() {
			if d.ID == id {
				return d.Rev
			}
		}
		return 0
	}
	r1 := rev(h.e)
	h.cmd("thread.markSeen", id, nil)
	r2 := rev(h.e)
	if r1 == 0 || r2 <= r1 {
		t.Fatalf("rev %d → %d", r1, r2)
	}
	h.m.StopAll()
	h.e.st.Close()
	st, _ := store.Open(h.db)
	defer st.Close()
	e2 := New(st)
	e2.Load()
	if r3 := rev(e2); r3 <= r2 {
		t.Fatalf("rev after restart %d <= %d", r3, r2)
	}
}

// events page back with before.
func TestEventsBefore(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("hello")
	h.wait(id, "done", state(core.Done))
	all := h.events(id)
	if len(all) < 4 {
		t.Fatalf("only %d events", len(all))
	}
	last := all[len(all)-1].Seq
	page, err := h.e.EventsBefore(id, last, 2)
	if err != nil || len(page) != 2 || page[1].Seq >= last || page[0].Seq >= page[1].Seq {
		t.Fatalf("page %+v %v", page, err)
	}
}

// the branch of the checkout is read after each run.
func TestBranchObserved(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	for _, args := range [][]string{{"init", "-q", "-b", "feat/lasso"}, {"commit", "-q", "--allow-empty", "-m", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = h.dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git: %v %s", err, out)
		}
	}
	id := h.create("hello")
	h.wait(id, "branch", func(t core.Thread, _ core.Attention) bool { return t.Branch == "feat/lasso" })
}

// SPEC 16.2 MCP binding: the token works from the moment the process
// starts, because the CLI connects its MCP servers before initialize.
func TestMCPTokenValidAtStartup(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("mcpstatus")
	th := h.wait(id, "done", state(core.Done))
	if th.Summary != "mcp: ok" {
		t.Fatalf("summary %q", th.Summary)
	}
}

// the host pushes when a thread enters asking or failed,
// once per transition; a snapshot or a visit does not push again.
func TestAttentionTransitionsNotify(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	var mu sync.Mutex
	got := []string{}
	h.e.OnAttention = func(d api.Thread, prev core.State) {
		mu.Lock()
		got = append(got, string(prev)+"→"+string(d.Attention.State))
		mu.Unlock()
	}
	guardDeps(t, h.e)
	count := func(to string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, g := range got {
			if strings.HasSuffix(g, "→"+to) {
				n++
			}
		}
		return n
	}
	id := h.create("ask")
	th := h.wait(id, "asking", state(core.Asking))
	// The notification follows the broadcast; wait for it, then check that
	// a visit does not send it again.
	eventually(t, "asking notified", func() bool { return count("asking") >= 1 })
	h.e.Snapshot()
	h.cmd("thread.markSeen", id, nil)
	if count("asking") != 1 {
		t.Fatalf("asking notified %d times: %v", count("asking"), got)
	}
	h.cmd("thread.answer", id, core.Args{"decisionId": th.Decisions[0].ID, "answers": map[string]any{"Which colour?": "Red"}})
	h.wait(id, "done", state(core.Done))
	id2 := h.create("fail")
	h.wait(id2, "failed", state(core.Failed))
	eventually(t, "failed notified", func() bool { return count("failed") >= 1 })
	if count("failed") != 1 {
		t.Fatalf("failed notified %d times: %v", count("failed"), got)
	}
}

// a host restart does not push old states again.
func TestRestartDoesNotRenotify(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("fail")
	h.wait(id, "failed", state(core.Failed))
	h.m.StopAll()
	h.e.st.Close()
	st, _ := store.Open(h.db)
	defer st.Close()
	e2 := New(st)
	e2.Load()
	n := 0
	e2.OnAttention = func(api.Thread, core.State) { n++ }
	guardDeps(t, e2)
	e2.Tick()
	if n != 0 {
		t.Fatalf("restart re-notified %d threads", n)
	}
}

// SPEC 6.2: a turn the CLI starts on its own (a background task
// finished) is a run too: working while it goes, done when it ends.
func TestTurnWithoutUserMessageIsARun(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("bg")
	h.wait(id, "working again in the second turn", func(t core.Thread, _ core.Attention) bool {
		return t.Running && t.Summary == "background task done"
	})
	th := h.wait(id, "done after the second turn", state(core.Done))
	starts := 0
	for _, e := range h.events(id) {
		if e.Type == "run.started" {
			starts++
		}
	}
	if starts != 2 || th.Running {
		t.Fatalf("run.started %d, running %v", starts, th.Running)
	}
}

// a background agent keeps the thread waiting after the
// turn; it is done when the agent completes; the timeline has both ends.
func TestBackgroundAgentWaiting(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	gate := filepath.Join(h.dir, "agentbg.done")
	id := h.create("agentbg " + gate)
	th := h.wait(id, "waiting with activity", func(t core.Thread, a core.Attention) bool {
		return a.State == core.Waiting && len(t.Tasks) == 1 && t.Tasks[0].Activity == "Running build"
	})
	if th.Tasks[0].ToolUses != 3 || th.Tasks[0].Description != "Design mobile" {
		t.Fatalf("task %+v", th.Tasks[0])
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	th = h.wait(id, "done", state(core.Done))
	if th.Tasks[0].Status != "completed" || th.Tasks[0].Summary != "Design delivered" {
		t.Fatalf("task %+v", th.Tasks[0])
	}
	evs := h.events(id)
	if !hasEvent(evs, "task", `"kind":"started"`) || !hasEvent(evs, "task", `"kind":"ended"`) {
		t.Fatal("task events missing")
	}
}

// running tasks become stopped when the host restarts.
func TestRestartStopsTasks(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("agentbg")
	h.wait(id, "waiting", func(t core.Thread, a core.Attention) bool {
		return a.State == core.Waiting && len(t.Tasks) == 1 && t.Tasks[0].Activity == "Running build"
	})
	h.e.st.Close()
	st, err := store.Open(h.db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e2 := New(st)
	if err := e2.Load(); err != nil {
		t.Fatal(err)
	}
	th, _ := e2.Thread(id)
	if th.RunningTasks() != 0 || len(th.Tasks) != 1 || th.Tasks[0].Status != core.TaskStopped {
		t.Fatalf("tasks after restart %+v", th.Tasks)
	}
}

// a deploy drains background agents too, so the
// engine reports a waiting thread as busy.
func TestRunningIncludesBackgroundTasks(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("agentbg")
	h.wait(id, "waiting", state(core.Waiting))
	busy := h.e.Running()
	if len(busy) != 1 || busy[0] != id {
		t.Fatalf("busy %v", busy)
	}
}

// an image goes inline and every attachment is listed with
// its path; the user event records them.
func TestAttachmentsReachTheAgent(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	png, _ := h.att.Save("shot.png", "image/png", strings.NewReader("\x89PNG fake"))
	pdf, _ := h.att.Save("report.pdf", "application/pdf", strings.NewReader("%PDF-1.7"))
	r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "look", "attachments": []any{png.ID, pdf.ID}})
	if !r.OK {
		t.Fatalf("%+v", r)
	}
	h.wait(r.ThreadID, "done", state(core.Done))
	evs := h.events(r.ThreadID)
	if !hasEvent(evs, "msg", "[image]") || hasEvent(evs, "msg", "[image] [image]") {
		t.Fatal("exactly one image block expected")
	}
	if !hasEvent(evs, "msg", "Attached: shot.png (image/png") || !hasEvent(evs, "msg", "Attached: report.pdf (application/pdf") || !hasEvent(evs, "msg", pdf.Path) {
		t.Fatal("attachments not listed with their paths")
	}
	if !hasEvent(evs, "user", `"name":"report.pdf"`) {
		t.Fatal("the user event does not record the attachments")
	}
	if r := h.cmd("thread.send", r.ThreadID, core.Args{"attachments": []any{pdf.ID}}); !r.OK {
		t.Fatalf("a message with only an attachment was refused: %+v", r)
	}
	if r := h.cmd("thread.create", "", core.Args{"cwd": h.dir, "text": "x", "attachments": []any{"0123456789abcdef0123"}}); r.OK {
		t.Fatal("an unknown attachment id was accepted")
	}
}

// a deploy may wait for a long drain; its deadline is its
// own, not the 10 minutes of other effects (found live: "context deadline
// exceeded" while the requesting thread was still working).
func TestEffectDeadlines(t *testing.T) {
	t.Parallel()
	if d := core.FyrEffects[core.FyrDeploy].Timeout; d < 45*time.Minute {
		t.Fatalf("deploy deadline %s is shorter than build, test and a 30 min drain", d)
	}
	if d := core.FyrEffects[core.FyrMerge].Timeout; d > 15*time.Minute || d < time.Minute {
		t.Fatalf("merge deadline %s", d)
	}
}

// #31: the owner merges from the PR tab through the command path; the result is an effect.result by the owner and, like every fyr
// action's result, it is sent to the agent.
func TestOwnerMergeFromTab(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("pr")
	h.wait(id, "pr", func(t core.Thread, _ core.Attention) bool { return t.MainPR() != nil })
	h.wait(id, "done", state(core.Done))
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{URL: t.MainPR().URL, Repo: t.MainPR().Repo, Number: t.MainPR().Number, State: "OPEN", Checks: "pass", Head: "abc1234def"}, now)
		return nil
	})
	if r := h.cmd("pr.merge", id, core.Args{"method": "fast"}); r.OK || r.Status != 400 {
		t.Fatalf("bad method: %+v", r)
	}
	r1 := h.cmdID("m1", "pr.merge", id, core.Args{"method": "rebase", "head": "abc1234def"})
	r2 := h.cmdID("m1", "pr.merge", id, core.Args{"method": "rebase", "head": "abc1234def"})
	if !r1.OK || !r2.OK {
		t.Fatalf("merge %+v %+v", r1, r2)
	}
	deadline := time.Now().Add(hangAfter)
	for !hasEvent(h.events(id), "effect.result", `"by":"owner"`) {
		if time.Now().After(deadline) {
			t.Fatal("no effect.result by the owner")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if h.r.n() != 1 {
		t.Fatalf("runner ran %d times, want 1 (receipt)", h.r.n())
	}
	h.r.mu.Lock()
	req := h.r.calls[0]
	h.r.mu.Unlock()
	if req.Action != "pr.merge" || req.Args["method"] != "rebase" || req.Args["pr"] != "https://github.com/acme/app/pull/42" {
		t.Fatalf("request %+v", req)
	}
	h.wait(id, "the agent was told", func(t core.Thread, _ core.Attention) bool {
		return strings.HasPrefix(t.Summary, "echo: [Fyr] The owner ran \"Merge PR\"") && strings.Contains(t.Summary, "succeeded")
	})
}

// Merge and Re-run are unavailable without an open, mergeable PR.
func TestOwnerPRActionsUnavailable(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("hello")
	h.wait(id, "done", state(core.Done))
	if r := h.cmd("pr.merge", id, nil); r.OK || r.Status != 409 {
		t.Fatalf("no PR: %+v", r)
	}
	if r := h.cmd("pr.rerunFailed", id, nil); r.OK || r.Status != 409 {
		t.Fatalf("no PR rerun: %+v", r)
	}
	set := func(p core.PR) {
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, p, now)
			return nil
		})
	}
	url := "https://github.com/acme/app/pull/9"
	set(core.PR{URL: url, Repo: "acme/app", Number: 9, State: "OPEN", Conflict: true})
	if r := h.cmd("pr.merge", id, nil); r.OK || !strings.Contains(r.Error, "conflict") {
		t.Fatalf("conflict: %+v", r)
	}
	if r := h.cmd("pr.rerunFailed", id, nil); !r.OK {
		t.Fatalf("rerun on an open PR: %+v", r)
	}
	set(core.PR{URL: url, Repo: "acme/app", Number: 9, State: "OPEN", Review: "CHANGES_REQUESTED"})
	if r := h.cmd("pr.merge", id, nil); r.OK || !strings.Contains(r.Error, "Changes requested") {
		t.Fatalf("changes requested: %+v", r)
	}
	set(core.PR{URL: url, Repo: "acme/app", Number: 9, State: "MERGED"})
	if r := h.cmd("pr.merge", id, nil); r.OK || r.Status != 409 {
		t.Fatalf("merged: %+v", r)
	}
	if r := h.cmd("pr.rerunFailed", id, nil); r.OK {
		t.Fatalf("rerun on a merged PR: %+v", r)
	}
}

// #32: the wire DTO keeps "pr" and "settleWhenMerged" for the client,
// derived from the main change; every PR is on the Changes board.
func TestDTOPRIsTheMainChange(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	id := h.create("hello")
	h.wait(id, "done", state(core.Done))
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{URL: "https://github.com/acme/app/pull/9", Repo: "acme/app", Number: 9, State: "OPEN", Checks: "pass"}, now)
		core.ChangePRObserved(t, core.PR{URL: "https://github.com/acme/app/pull/10", Repo: "acme/app", Number: 10, State: "OPEN", Checks: "pass"}, now)
		return nil
	})
	if r := h.cmd("thread.settleWhenMerged", id, nil); !r.OK {
		t.Fatalf("settle when merged: %+v", r)
	}
	var wire struct {
		ID               string                `json:"id"`
		PR               *struct{ URL string } `json:"pr"`
		SettleWhenMerged bool                  `json:"settleWhenMerged"`
		Changes          []struct {
			PR *struct{ URL string } `json:"pr"`
		} `json:"changes"`
	}
	for _, d := range h.e.Snapshot() {
		if d.ID == id {
			b, _ := json.Marshal(d)
			json.Unmarshal(b, &wire)
		}
	}
	if wire.PR == nil || wire.PR.URL != "https://github.com/acme/app/pull/9" || !wire.SettleWhenMerged {
		t.Fatalf("dto pr %+v settleWhenMerged %v", wire.PR, wire.SettleWhenMerged)
	}
	if len(wire.Changes) != 2 || wire.Changes[0].PR == nil || wire.Changes[1].PR == nil || wire.Changes[1].PR.URL != "https://github.com/acme/app/pull/10" {
		t.Fatalf("changes board: %+v", wire.Changes)
	}
}

// #33: the wire DTO keeps settledAt, settleWhenDone, settleWhen, liveView
// and project, derived from the thread's Settle and Live and its project;
// thread.settle itself is not sent.
func TestDTODerivesSettleViewAndProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	h.cmd("project.create", "", core.Args{"name": "Kök", "folder": h.dir})
	id := h.create("hello")
	h.wait(id, "done", state(core.Done))
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		c, _, _ := core.OpenChange(t, core.ChangeOpen{Key: "doc:x", Kind: core.KindDoc, Title: "Doc"}, core.ByAgent, now)
		t.Running = true
		core.SettleWhenDone(t, core.ByAgent, now)
		core.SettleWhenReached(t, c.ID, core.PhaseReview, core.ByAgent, now)
		core.SetView(t, true)
		return nil
	})
	wire := map[string]any{}
	b, _ := json.Marshal(dtoOf(h.e, id))
	json.Unmarshal(b, &wire)
	sw, _ := wire["settleWhen"].(map[string]any)
	if wire["settleWhenDone"] != true || sw == nil || sw["phase"] != string(core.PhaseReview) || wire["liveView"] != true || wire["project"] != "Kök" {
		t.Fatalf("dto: %s", b)
	}
	if _, ok := wire["settle"]; ok || wire["settledAt"] != nil {
		t.Fatalf("dto sends settle: %s", b)
	}
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event { core.RunEnded(t, nil, now); return nil })
	b, _ = json.Marshal(dtoOf(h.e, id))
	wire = map[string]any{}
	json.Unmarshal(b, &wire)
	if wire["settledAt"] == nil || wire["settleWhenDone"] != nil || wire["settleWhen"] != nil {
		t.Fatalf("dto after the run: %s", b)
	}
}

// #167: a fyrd with another database (an agent's `fyrd serve -data
// scratch` that reached the live runner) adopts nothing and ends nothing:
// the live thread's process keeps its pending question, and the live fyrd
// still gets it and its answer reaches the CLI.
func TestAdoptLeavesAnotherInstallsProcesses(t *testing.T) {
	t.Parallel()
	sock := rnr.SocketPath(t.TempDir())
	srv := &rnr.Server{Logf: testLogf(t)}
	if err := srv.Listen(sock); err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close(time.Second) })
	rc := &rnr.Client{Path: sock}
	dir := t.TempDir()
	db := filepath.Join(dir, "fyr.db")

	h := startHarnessWith(t, dir, db, time.Minute, rc, nil)
	id := h.create("approve")
	th := h.wait(id, "asking", state(core.Asking))
	did := th.Decisions[0].ID
	h.m.StopAll()
	h.e.st.Close()

	procs, _ := rc.List()
	other := t.TempDir()
	stray := startHarnessWith(t, other, filepath.Join(other, "fyr.db"), time.Minute, rc, agent.Kept(procs))
	stray.m.Adopt(procs)
	time.Sleep(100 * time.Millisecond)
	after, err := rc.List()
	if err != nil || len(after) != 1 || after[0].Exited || after[0].ID != procs[0].ID {
		t.Fatalf("another install's fyrd ended the live process: %+v %v", after, err)
	}

	h2 := startHarnessWith(t, dir, db, time.Minute, rc, agent.Kept(after))
	h2.m.Adopt(after)
	deadline := time.Now().Add(hangAfter)
	for {
		if r := h2.cmd("thread.answer", id, core.Args{"decisionId": did, "allow": true}); r.OK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the pending question did not come back to the live fyrd")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if th := h2.wait(id, "done", state(core.Done)); th.Summary != "Permission: allow" || th.Failure != nil {
		t.Fatalf("summary %q failure %+v", th.Summary, th.Failure)
	}
}

// greenHead is the poller's read of a PR whose checks passed on head
// (a merge ask opens then).
func greenHead(h *harness, id, url, head string) {
	repo, n, _ := core.ParsePR(url)
	coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
		core.PRObserved(t, core.PR{URL: url, Repo: repo, Number: n, State: "OPEN", Checks: core.ChecksPass, Head: head, MergeState: "CLEAN"}, now)
		return nil
	})
}

package engine

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/store"
)

// callAs calls a Fyr tool as the agent of thread `as`.
func callAs(t *testing.T, e *Engine, as, tool string, args map[string]any) (string, bool) {
	t.Helper()
	srv := mcp.New(func(string) (string, bool) { return as, true })
	e.Tools(srv)
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	req := httptest.NewRequest("POST", "/mcp", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer x")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	var out struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Result.Content) == 0 {
		t.Fatalf("no result: %s", w.Body.String())
	}
	return out.Result.Content[0].Text, out.Result.IsError
}

// list and read other threads.
func TestThreadsListAndRead(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("hello from A")
	b := h.create("lasso work")
	h.wait(a, "done", state(core.Done))
	h.wait(b, "done", state(core.Done))
	list, isErr := callAs(t, h.e, a, "threads", map[string]any{})
	if isErr || !strings.Contains(list, b) || !strings.Contains(list, "lasso work") || !strings.Contains(list, "done") {
		t.Fatalf("%v %q", isErr, list)
	}
	// the tool shows the owner's pin.
	if r := h.cmd("thread.pin", b, nil); !r.OK {
		t.Fatalf("pin: %+v", r)
	}
	list, _ = callAs(t, h.e, a, "threads", map[string]any{})
	if !strings.Contains(list, b+" · pinned · ") || strings.Contains(list, a+" · pinned") {
		t.Fatalf("the pin is not shown: %q", list)
	}
	only, _ := callAs(t, h.e, a, "threads", map[string]any{"query": "lasso"})
	if strings.Contains(only, "hello from A") {
		t.Fatalf("query did not filter: %q", only)
	}
	text, isErr := callAs(t, h.e, a, "thread_read", map[string]any{"id": b})
	if isErr || !strings.Contains(text, "lasso work") || !strings.Contains(text, "echo: lasso work") || len(text) > 8000 {
		t.Fatalf("%v %q", isErr, text)
	}
}

// last counts messages, so a long run of tool calls
// after the last words does not hide them, and the result says when older
// events were left out.
func TestThreadReadSkipsToolCalls(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("reader")
	b := h.create("busy worker")
	h.wait(a, "done", state(core.Done))
	h.wait(b, "done", state(core.Done))
	now := h.e.Now()
	msg := func(c map[string]any) map[string]any {
		return map[string]any{"type": "assistant", "message": map[string]any{"content": []any{c}}}
	}
	if _, err := h.e.st.Write(func(tx *store.Tx) error {
		if err := tx.Append(b, "msg", msg(map[string]any{"type": "text", "text": "the words before the tools"}), now); err != nil {
			return err
		}
		for i := 0; i < 1200; i++ {
			if err := tx.Append(b, "msg", msg(map[string]any{"type": "tool_use", "name": "Bash", "input": map[string]any{}}), now); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	text, isErr := callAs(t, h.e, a, "thread_read", map[string]any{"id": b})
	if isErr || !strings.Contains(text, "the words before the tools") || !strings.Contains(text, "(1200 tool calls)") {
		t.Fatalf("the words were pushed out by tool calls: %v %q", isErr, text)
	}
	if !strings.Contains(text, "User: busy worker") || strings.Contains(text, "older events not read") {
		t.Fatalf("reading the whole thread says it skipped: %q", text)
	}
	one, _ := callAs(t, h.e, a, "thread_read", map[string]any{"id": b, "last": 1})
	if !strings.Contains(one, "the words before the tools") || strings.Contains(one, "User: busy worker") || !strings.Contains(one, "older events not read") {
		t.Fatalf("last: 1 is not the newest message alone with a note: %q", one)
	}
}

// send to another thread starts its run and says who sent it.
func TestThreadSend(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("coordinator")
	b := h.create("worker")
	h.wait(b, "done", state(core.Done))
	if _, isErr := callAs(t, h.e, a, "thread_send", map[string]any{"id": b, "text": "please rebase"}); isErr {
		t.Fatal("send failed")
	}
	// The run, then Fyr's one question what the thread waits for, so the words are read in the log.
	h.wait(b, "second turn", func(t core.Thread, _ core.Attention) bool { return t.RunEnds >= 3 })
	if !hasEvent(h.events(b), "msg", "From thread") || !hasEvent(h.events(b), "msg", "please rebase") {
		t.Fatalf("the receiving agent cannot tell who sent it: %+v", h.events(b))
	}
	if !hasEvent(h.events(b), "user", `"from":"`+a+`"`) {
		t.Fatal("the user event does not record the sender")
	}
	asking := h.create("ask")
	h.wait(asking, "asking", state(core.Asking))
	// it is kept for after the owner's answer, not refused.
	if text, isErr := callAs(t, h.e, a, "thread_send", map[string]any{"id": asking, "text": "Blue"}); isErr || !strings.Contains(text, "Kept") {
		t.Fatalf("a send to a thread with an open question is not kept: %v %q", isErr, text)
	}
	if th, _ := h.e.Thread(asking); len(th.Kept) != 1 || len(th.Decisions) != 1 {
		t.Fatalf("kept %+v, decisions %+v", th.Kept, th.Decisions)
	}
}

// a coordinating thread's message to a member whose
// card is open reaches the member's agent after the owner answers, marked as
// having waited and as the coordinator's, never as the owner's answer.
func TestThreadSendKeptUntilTheOwnerAnswers(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	lead := h.create("coordinator")
	member := h.create("worker")
	h.wait(member, "done", state(core.Done))
	if out, isErr := callAs(t, h.e, member, "ask", map[string]any{"questions": []any{
		map[string]any{"question": "Which database?", "options": []any{map[string]any{"label": "Postgres"}, map[string]any{"label": "SQLite"}}},
	}}); isErr {
		t.Fatalf("ask: %s", out)
	}
	out, isErr := callAs(t, h.e, lead, "thread_send", map[string]any{"id": member, "text": "use plan B"})
	if isErr || !strings.Contains(out, "Kept") {
		t.Fatalf("thread_send: %v %q", isErr, out)
	}
	th, _ := h.e.Thread(member)
	if len(th.Kept) != 1 || strings.Contains(th.Summary, "plan B") {
		t.Fatalf("the message reached the agent while the card is open: kept %+v summary %q", th.Kept, th.Summary)
	}
	if r := h.cmdID("a1", "thread.answer", member, core.Args{"decisionId": th.Decisions[0].ID, "answers": map[string]any{"Which database?": "SQLite"}}); !r.OK {
		t.Fatalf("answer: %+v", r)
	}
	th = h.wait(member, "kept message delivered", func(t core.Thread, _ core.Attention) bool {
		return strings.Contains(t.Summary, "From thread") && strings.Contains(t.Summary, "(Kept ")
	})
	if !hasEvent(h.events(member), "user", "use plan B") || !hasEvent(h.events(member), "user", "not the owner's answer") {
		t.Fatal("the delivered message is not the sender's text marked as having waited")
	}
	if len(th.Kept) != 0 {
		t.Fatalf("kept after delivery: %+v", th.Kept)
	}
	if !hasEvent(h.events(member), "user", `"from":"`+lead+`"`) {
		t.Fatal("the user event does not record the sender")
	}
}

// V0.thread-send-limit: at most 10 messages per 5 minutes per thread.
func TestThreadSendLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("sender")
	b := h.create("other")
	target := h.create("target")
	h.wait(target, "done", state(core.Done))
	now := time.Now()
	h.e.SetNow(func() time.Time { return readClock(&now) })
	for i := 0; i < 10; i++ {
		if text, isErr := callAs(t, h.e, a, "thread_send", map[string]any{"id": target, "text": "ping"}); isErr {
			t.Fatalf("send %d refused early: %q", i+1, text)
		}
	}
	if text, isErr := callAs(t, h.e, a, "thread_send", map[string]any{"id": target, "text": "too many"}); !isErr || !strings.Contains(text, "10 messages per 5 minutes") {
		t.Fatalf("send limit not enforced: %v %q", isErr, text)
	}
	// Another thread has its own window.
	if text, isErr := callAs(t, h.e, b, "thread_send", map[string]any{"id": target, "text": "from b"}); isErr {
		t.Fatalf("other thread refused: %q", text)
	}
	// After 5 minutes, the sender's window slides open again.
	setClock(&now, now.Add(5*time.Minute+time.Second))
	if text, isErr := callAs(t, h.e, a, "thread_send", map[string]any{"id": target, "text": "after window"}); isErr {
		t.Fatalf("send refused after 5 minutes: %q", text)
	}
}

// new threads record their parent. at most 12 an hour.
func TestThreadNewAndLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("parent")
	// only the owner starts a thread with nothing in it.
	if text, isErr := callAs(t, h.e, a, "thread_new", map[string]any{"cwd": h.dir, "text": " ", "title": "Empty"}); !isErr || !strings.Contains(text, "text is required") {
		t.Fatalf("an agent started an empty thread: %v %q", isErr, text)
	}
	text, isErr := callAs(t, h.e, a, "thread_new", map[string]any{"cwd": h.dir, "text": "child work", "title": "Child"})
	if isErr {
		t.Fatalf("%q", text)
	}
	var child string
	for _, d := range h.e.Snapshot() {
		if d.Title == "Child" {
			child = d.ID
			if d.Parent != a {
				t.Fatalf("parent %q", d.Parent)
			}
		}
	}
	h.wait(child, "child done", state(core.Done))
	for i := 0; i < 11; i++ {
		if _, isErr := callAs(t, h.e, a, "thread_new", map[string]any{"cwd": h.dir, "text": "more"}); isErr {
			t.Fatalf("new %d refused early", i+2)
		}
	}
	if text, isErr := callAs(t, h.e, a, "thread_new", map[string]any{"cwd": h.dir, "text": "too many"}); !isErr || !strings.Contains(text, "limit") {
		t.Fatalf("limit not enforced: %v %q", isErr, text)
	}
}

// thread_rename names this thread or a thread it started,
// never another of the owner's threads.
func TestThreadRenameTool(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("parent")
	other := h.create("other")
	if text, isErr := callAs(t, h.e, a, "thread_rename", map[string]any{"title": "Acme token"}); isErr {
		t.Fatalf("%q", text)
	}
	if th, _ := h.e.Thread(a); th.Title != "Acme token" {
		t.Fatalf("title %q", th.Title)
	}
	if _, isErr := callAs(t, h.e, a, "thread_new", map[string]any{"cwd": h.dir, "text": "child work", "title": "Child"}); isErr {
		t.Fatal("thread_new")
	}
	var child string
	for _, d := range h.e.Snapshot() {
		if d.Title == "Child" {
			child = d.ID
		}
	}
	if text, isErr := callAs(t, h.e, a, "thread_rename", map[string]any{"id": child, "title": "Child: tests"}); isErr {
		t.Fatalf("rename child: %q", text)
	}
	if th, _ := h.e.Thread(child); th.Title != "Child: tests" {
		t.Fatalf("child title %q", th.Title)
	}
	before, _ := h.e.Thread(other)
	if text, isErr := callAs(t, h.e, a, "thread_rename", map[string]any{"id": other, "title": "Taken"}); !isErr || !strings.Contains(text, "started") {
		t.Fatalf("renamed an unrelated thread: %v %q", isErr, text)
	}
	if th, _ := h.e.Thread(other); th.Title != before.Title {
		t.Fatalf("other title %q", th.Title)
	}
}

// #48: thread_send and thread_new send agent-source Inputs that name the
// sending thread, so the field rights apply: the agent's message does not
// mark the owner's view seen, and an agent cannot file a thread in a
// project or turn on its live view.
func TestAgentThreadToolsAreAgentInputs(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("coordinator")
	b := h.create("worker")
	h.wait(b, "done", state(core.Done))
	seenOf := func(id string) time.Time {
		for _, d := range h.e.Snapshot() {
			if d.ID == id {
				return d.View.SeenAt
			}
		}
		t.Fatalf("no thread %s", id)
		return time.Time{}
	}
	seen := seenOf(b)
	if _, isErr := callAs(t, h.e, a, "thread_send", map[string]any{"id": b, "text": "please rebase"}); isErr {
		t.Fatal("send failed")
	}
	h.wait(b, "second turn", func(t core.Thread, _ core.Attention) bool { return t.RunEnds >= 2 })
	if got := seenOf(b); !got.Equal(seen) {
		t.Fatalf("the agent's message marked the owner's view seen: %v → %v", seen, got)
	}
	if !hasEvent(h.events(b), "command", `"from":"`+a+`"`) {
		t.Fatal("the receiving thread's Input does not name the sending thread")
	}

	p := h.cmd("project.create", "", core.Args{"name": "Owner's"})
	pid, _ := p.Result.(map[string]any)["id"].(string)
	for _, args := range []core.Args{{"projectId": pid}, {"view": true}} {
		args["cwd"], args["text"] = h.dir, "child"
		r := h.e.submit(core.Input{Source: core.FromAgent, From: a, Kind: "thread.create", Args: args, CmdID: NewID("agent_")})
		if r.OK || r.Status != 403 {
			t.Fatalf("an agent wrote an owner-only field with %v: %+v", args, r)
		}
	}
	text, isErr := callAs(t, h.e, a, "thread_new", map[string]any{"cwd": h.dir, "text": "child work", "title": "Child"})
	if isErr {
		t.Fatalf("%q", text)
	}
	child := strings.TrimSuffix(strings.TrimPrefix(text, "Started thread "), ".")
	if th, _ := h.e.Thread(child); th.Parent != a || th.ProjectManual {
		t.Fatalf("child: parent %q manual %v", th.Parent, th.ProjectManual)
	}
}

// the agent's watch {workDone, then settle} (once settle_when done)
// on a pinned thread says it waits for the owner.
func TestSettleWhenOnAPinnedThreadSaysItWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("coordinator")
	h.wait(a, "done", state(core.Done))
	b := h.create("other")
	h.wait(b, "done", state(core.Done))
	done := map[string]any{"when": map[string]any{"kind": "workDone"}, "then": "settle"}
	if out, _ := callAs(t, h.e, b, "watch", done); strings.Contains(out, "pinned") {
		t.Fatalf("an unpinned thread got the pin note: %q", out)
	}
	if r := h.cmd("thread.pin", a, nil); !r.OK {
		t.Fatalf("pin: %+v", r)
	}
	out, isErr := callAs(t, h.e, a, "watch", done)
	if isErr || !strings.Contains(out, "The owner pinned this thread") {
		t.Fatalf("%v %q", isErr, out)
	}
	if th, _ := h.e.Thread(a); th.Settle.At != nil {
		t.Fatal("a pinned thread settled")
	}
}

// V0.multi-repo-hygiene: thread_new {project} resolves cwd from the host
// project's folder, files the child in that project so its provider policy and
// playbook apply automatically, joins the caller's goal unless separate: true,
// and returns clear errors for unknown or folder-less projects.
func TestThreadNewWithProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	wmDir := filepath.Join(h.dir, "acme-wm")
	barDir := filepath.Join(h.dir, "acme-bar")
	subDir := filepath.Join(barDir, "sub")
	os.MkdirAll(wmDir, 0o755)
	os.MkdirAll(subDir, 0o755)

	newProject(t, h, core.Args{"name": "acme-wm", "folder": wmDir})
	barID := newProject(t, h, core.Args{"name": "acme-bar", "folder": barDir})
	noFolderID := newProject(t, h, core.Args{"name": "no-folder"})
	if r := h.cmd(core.KindProjectLearn, "", core.Args{"id": barID, "slot": "run", "how": "make bar"}); !r.OK {
		t.Fatalf("learn: %+v", r)
	}

	// Start a parent thread in acme-wm inside a goal with one point.
	r := h.cmd("thread.create", "", core.Args{"cwd": wmDir, "text": "lead work", "goal": true})
	if !r.OK {
		t.Fatalf("create parent: %+v", r)
	}
	parent := r.ThreadID
	h.wait(parent, "parent done", state(core.Done))
	g := h.e.goalOf(parent)
	if g == nil {
		t.Fatal("parent has no goal")
	}
	if r := h.cmd(core.KindGoalPoints, "", core.Args{"id": g.ID, "points": []any{map[string]any{"text": "update bar"}}}); !r.OK {
		t.Fatalf("points: %+v", r)
	}

	// V0.lead-hands-over: a brief alone is enough; the new thread works in
	// this thread's folder, and the answer says which.
	if out, isErr := callAs(t, h.e, parent, "thread_new", map[string]any{"text": "brief"}); isErr || !strings.Contains(out, " in "+wmDir+".") {
		t.Fatalf("missing cwd & project: isErr=%v out=%q", isErr, out)
	}
	// Unknown project and folder-less project fail cleanly.
	if out, isErr := callAs(t, h.e, parent, "thread_new", map[string]any{"project": "unknown", "text": "brief"}); !isErr || !strings.Contains(out, "no project") {
		t.Fatalf("unknown project: isErr=%v out=%q", isErr, out)
	}
	if out, isErr := callAs(t, h.e, parent, "thread_new", map[string]any{"project": noFolderID, "text": "brief"}); !isErr || !strings.Contains(out, "no folder") {
		t.Fatalf("no folder project: isErr=%v out=%q", isErr, out)
	}
	// cwd outside project's folder is refused.
	if out, isErr := callAs(t, h.e, parent, "thread_new", map[string]any{"project": "acme-bar", "cwd": wmDir, "text": "brief"}); !isErr || !strings.Contains(out, "outside project") {
		t.Fatalf("cwd outside project: isErr=%v out=%q", isErr, out)
	}

	// By project name: resolves cwd, sets ProjectID, applies playbook, joins goal on p1.
	out, isErr := callAs(t, h.e, parent, "thread_new", map[string]any{"project": "acme-bar", "text": "bar task", "title": "Bar child", "point": "p1"})
	if isErr {
		t.Fatalf("thread_new by name: %q", out)
	}
	child := strings.TrimSuffix(strings.TrimPrefix(out, "Started thread "), ".")
	h.wait(child, "child done", state(core.Done))
	th, ok := h.e.Thread(child)
	if !ok || th.Cwd != barDir || th.ProjectID != barID || th.ProjectManual {
		t.Fatalf("child thread: cwd=%q proj=%q manual=%v", th.Cwd, th.ProjectID, th.ProjectManual)
	}
	if pp := h.e.ProjectPrompt(child); !strings.Contains(pp, "make bar") {
		t.Fatalf("child prompt missing target project playbook:\n%s", pp)
	}
	if cg := h.e.goalOf(child); cg == nil || cg.ID != g.ID || len(cg.Points) == 0 || !slices.Contains(cg.Points[0].Threads, child) {
		t.Fatalf("child did not join goal/point: %+v", cg)
	}

	// By project ID with relative cwd and separate: true.
	out, isErr = callAs(t, h.e, parent, "thread_new", map[string]any{"project": barID, "cwd": "sub", "text": "separate task", "separate": true})
	if isErr {
		t.Fatalf("thread_new separate: %q", out)
	}
	sep := strings.TrimSuffix(strings.TrimPrefix(out, "Started thread "), ".")
	h.wait(sep, "sep done", state(core.Done))
	thSep, _ := h.e.Thread(sep)
	if thSep.Cwd != subDir || thSep.ProjectID != barID {
		t.Fatalf("sep thread: cwd=%q proj=%q", thSep.Cwd, thSep.ProjectID)
	}
	if h.e.goalOf(sep) != nil {
		t.Fatal("separate: true still joined the parent's goal")
	}

	// Target project's Strict ProviderPolicy applies automatically (fail-closed when empty).
	strictDir := filepath.Join(h.dir, "acme-strict")
	os.MkdirAll(strictDir, 0o755)
	strictID := newProject(t, h, core.Args{"name": "acme-strict", "folder": strictDir})
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{"id": strictID, "providers": map[string]any{"strict": true}}); !r.OK {
		t.Fatalf("strict policy: %+v", r)
	}
	if out, isErr := callAs(t, h.e, parent, "thread_new", map[string]any{"project": "acme-strict", "text": "strict task"}); !isErr {
		t.Fatalf("expected strict provider policy refusal, got: %q", out)
	}
}

// issue_link links an issue to the agent's own thread
// and unlinks it; a URL that is not an issue is refused.
func TestIssueLinkTool(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("work")
	if text, isErr := callAs(t, h.e, a, "issue_link", map[string]any{"issue": "https://github.com/acme/app/issues/12#issuecomment-3"}); isErr || !strings.Contains(text, "Linked https://github.com/acme/app/issues/12") {
		t.Fatalf("%q", text)
	}
	if th, _ := h.e.Thread(a); len(th.Issues) != 1 || th.Issues[0].Via != core.IssueViaAgent {
		t.Fatalf("issues %+v", th.Issues)
	}
	if got := (PRWatch{E: h.e}).Issues(); len(got) != 1 || got[0].ID != a {
		t.Fatalf("watched %+v", got)
	}
	if _, isErr := callAs(t, h.e, a, "issue_link", map[string]any{"issue": "https://github.com/acme/app/pull/12"}); !isErr {
		t.Fatal("a PR URL was linked")
	}
	if _, isErr := callAs(t, h.e, a, "issue_link", map[string]any{"issue": "https://github.com/acme/app/issues/12", "unlink": true}); isErr {
		t.Fatal("unlink")
	}
	if th, _ := h.e.Thread(a); len(th.Issues) != 0 {
		t.Fatalf("issues after unlink %+v", th.Issues)
	}
}

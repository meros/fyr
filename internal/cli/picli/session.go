package picli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/runner"
	"github.com/meros/fyr/internal/tokens"
)

// A session's life on pi's RPC (proved against pi 1.8.0):
//
//   - A message sent while pi is idle is a `prompt`; its response says the run
//     "started" (or "handled": an extension command ran, no run). The run
//     ends with `agent_settled`: pi does nothing more by itself after it
//     (retries, compaction and queued messages come before it).
//   - A message sent during a run is a `prompt` with streamingBehavior
//     "steer": pi gives it to the agent once the step it is on ends, as a
//     user message of the same run (decision 0048: Fyr says "accepted", then
//     "read" when that user message comes). Steering mode "all" hands every
//     waiting steer over at that step.
//   - A /command sent during a run waits in Fyr's queue for the run's end:
//     pi runs an extension command at once, outside the run.
//   - A run pi starts by itself (an extension's message) is a turn too.

type spec struct {
	Log            io.Writer
	Model          string
	Session        string
	PermissionMode string
	AllowedTools   []string
	Cleanup        func()
	// LoginDir is the pi folder of a login account, "" for a key.
	LoginDir string
	// Reattach state (V0.90).
	Running bool
	Queued  []cli.QueuedMessage
}

type queued struct {
	id      string
	content []cli.Msg
}

type answer struct {
	data cli.Msg
	err  error
}

type session struct {
	*runner.Link
	h    cli.Handlers
	spec spec

	pmu     sync.Mutex
	pending map[string]chan answer
	n       atomic.Int64

	// emitMu keeps the events of one step together. Lock order: emitMu -> mu.
	emitMu sync.Mutex
	mu     sync.Mutex
	cp     cli.Checkpoints
	cpSet  bool
	sid    string
	model  string
	told   bool // SessionStarted went out
	// running: a run is under way, from the prompt that starts it to its
	// agent_settled; echo: the run's own prompt has not come back yet as its
	// user message.
	running    bool
	echo       bool
	queue      []queued
	turnIDs    []string // the messages the turn took
	accepted   []string // steers the agent has not read yet
	closed     bool     // input closed: end after the turn
	killed     bool
	openAsks   map[string]bool
	turnStart  time.Time
	turns      int
	lastText   string
	errText    string
	usage      map[string]tokens.Count
	turnClosed bool

	readDone chan struct{}
	out      chan cli.Batch
	done     chan struct{}
	err      error
}

func open(p runner.Pipe, s spec, h cli.Handlers, reattached bool) *session {
	c := &session{
		Link:     runner.NewLink(p, s.Log),
		h:        h,
		spec:     s,
		pending:  map[string]chan answer{},
		sid:      s.Session,
		model:    s.Model,
		told:     reattached && s.Session != "",
		openAsks: map[string]bool{},
		readDone: make(chan struct{}),
		out:      make(chan cli.Batch, 256),
		done:     make(chan struct{}),
	}
	if reattached {
		c.n.Store(1_000_000)
		c.running = s.Running
		for _, q := range s.Queued {
			c.queue = append(c.queue, queued{id: q.ID, content: q.Content})
		}
		if c.running {
			c.turnStart = time.Now()
		}
	}
	go c.read()
	if reattached && !c.running && len(c.queue) > 0 {
		go c.next()
	}
	return c
}

func (c *session) Events() <-chan cli.Batch { return c.out }
func (c *session) Done() <-chan struct{}    { return c.done }
func (c *session) Err() error               { return c.err }

func (c *session) emit(seq int64, evs ...cli.Event) {
	if seq > 0 {
		c.Note(seq, true)
	}
	c.out <- cli.Batch{Events: evs, Seq: seq}
}

// command writes one RPC command and waits for its response's data.
func (c *session) command(ctx context.Context, msg cli.Msg) (cli.Msg, error) {
	wait, err := c.send(msg)
	if err != nil {
		return nil, err
	}
	return wait(ctx)
}

// send writes a command and returns the wait for its response.
func (c *session) send(msg cli.Msg) (func(context.Context) (cli.Msg, error), error) {
	id := "fyr-" + strconv.FormatInt(c.n.Add(1), 10)
	ch := make(chan answer, 1)
	c.pmu.Lock()
	c.pending[id] = ch
	c.pmu.Unlock()
	drop := func() {
		c.pmu.Lock()
		delete(c.pending, id)
		c.pmu.Unlock()
	}
	m := cli.Msg{"id": id}
	for k, v := range msg {
		m[k] = v
	}
	if err := c.Write(m); err != nil {
		drop()
		return nil, err
	}
	typ, _ := msg["type"].(string)
	return func(ctx context.Context) (cli.Msg, error) {
		defer drop()
		select {
		case a := <-ch:
			return a.data, a.err
		case <-c.readDone:
			return nil, fmt.Errorf("process exited before %s was answered", typ)
		case <-ctx.Done():
			return nil, fmt.Errorf("%s: %w", typ, ctx.Err())
		}
	}, nil
}

// Initialize reads the session's id and model, has pi hand over every
// waiting steer at once, and answers with pi's commands (skills, prompt
// templates, extension commands) as `{response: {commands}}`.
func (c *session) Initialize(ctx context.Context, cp cli.Checkpoints) (cli.Msg, error) {
	c.mu.Lock()
	c.cp, c.cpSet = cp, true
	c.mu.Unlock()
	st, err := c.command(ctx, cli.Msg{"type": "get_state"})
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if sid, _ := st["sessionId"].(string); sid != "" {
		c.sid = sid
	}
	if m := modelID(st["model"]); m != "" {
		c.model = m
	}
	c.mu.Unlock()
	if _, err := c.command(ctx, cli.Msg{"type": "set_steering_mode", "mode": "all"}); err != nil {
		return nil, err
	}
	var cmds []any
	if res, err := c.command(ctx, cli.Msg{"type": "get_commands"}); err == nil {
		raw, _ := res["commands"].([]any)
		for _, x := range raw {
			m, _ := x.(map[string]any)
			name, _ := m["name"].(string)
			if name == "" {
				continue
			}
			desc, _ := m["description"].(string)
			cmds = append(cmds, cli.Msg{"name": name, "description": desc})
		}
	}
	return cli.Msg{"response": cli.Msg{"commands": cmds}}, nil
}

// modelID is pi's model object as Fyr names it: "<provider>/<id>".
func modelID(v any) string {
	m, _ := v.(map[string]any)
	p, _ := m["provider"].(string)
	id, _ := m["id"].(string)
	if p == "" || id == "" {
		return id
	}
	return p + "/" + id
}

// SendUser gives pi a message: a prompt when it is idle, a steer during a
// run, or Fyr's queue (a /command during a run, or behind a queued one).
func (c *session) SendUser(content []cli.Msg, uuid string) error {
	c.emitMu.Lock()
	defer c.emitMu.Unlock()
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("session input is closed")
	}
	if c.running && len(c.queue) == 0 && !slash(content) {
		if uuid != "" {
			c.turnIDs = append(c.turnIDs, uuid)
			c.accepted = append(c.accepted, uuid)
		}
		c.mu.Unlock()
		msg := prompt(content)
		msg["streamingBehavior"] = "steer"
		wait, err := c.send(msg)
		if err != nil {
			return err
		}
		if uuid != "" {
			c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Accepted})
		}
		go func() {
			if _, err := wait(context.Background()); err != nil && uuid != "" {
				// pi refused it (the run ended meanwhile): it goes again as a prompt.
				c.emitMu.Lock()
				c.mu.Lock()
				c.accepted = remove(c.accepted, uuid)
				c.turnIDs = remove(c.turnIDs, uuid)
				c.queue = append([]queued{{id: uuid, content: content}}, c.queue...)
				c.mu.Unlock()
				c.emitMu.Unlock()
				c.next()
			}
		}()
		return nil
	}
	if c.running || len(c.queue) > 0 {
		c.queue = append(c.queue, queued{id: uuid, content: content})
		c.mu.Unlock()
		if uuid != "" {
			c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Queued})
		}
		return nil
	}
	c.mu.Unlock()
	return c.startLocked(queued{id: uuid, content: content})
}

// startLocked starts a run with q's message; emitMu is held.
func (c *session) startLocked(q queued) error {
	c.mu.Lock()
	c.running, c.echo, c.turnClosed = true, true, false
	c.turnIDs = nil
	if q.id != "" {
		c.turnIDs = []string{q.id}
	}
	c.resetTurnLocked()
	first := !c.told
	c.told = true
	sid, model := c.sid, c.model
	c.mu.Unlock()
	wait, err := c.send(prompt(q.content))
	if err != nil {
		c.mu.Lock()
		c.running = false
		c.mu.Unlock()
		return err
	}
	evs := []cli.Event{cli.TurnStarted{}}
	if q.id != "" {
		evs = append([]cli.Event{cli.Delivery{MessageID: q.id, State: cli.Started}}, evs...)
	}
	if first && sid != "" {
		evs = append(evs, cli.SessionStarted{SessionID: sid, Model: model, Reads: cli.ReadsAtStep})
	}
	c.emit(0, evs...)
	go func() {
		res, err := wait(context.Background())
		d, _ := res["disposition"].(string)
		switch {
		case err != nil && isClosed(c.readDone):
		case err != nil:
			c.endTurn(0, false, err.Error())
		case d == "handled":
			c.endTurn(0, false, "")
		}
	}()
	return nil
}

func (c *session) resetTurnLocked() {
	c.accepted, c.turns, c.lastText, c.errText = nil, 0, "", ""
	c.usage = map[string]tokens.Count{}
	c.turnStart = time.Now()
}

// next starts the queue's first message once no run is under way.
func (c *session) next() {
	c.emitMu.Lock()
	defer c.emitMu.Unlock()
	c.mu.Lock()
	if c.running || len(c.queue) == 0 || isClosed(c.readDone) {
		closeNow := !c.running && len(c.queue) == 0 && c.closed
		c.mu.Unlock()
		if closeNow {
			c.Pipe().CloseInput()
		}
		return
	}
	q := c.queue[0]
	c.queue = c.queue[1:]
	c.mu.Unlock()
	if err := c.startLocked(q); err != nil && q.id != "" {
		c.emit(0, cli.Delivery{MessageID: q.id, State: cli.Cancelled})
	}
}

// endTurn closes the run: the messages it took are read, and its result
// goes out with seq (the line of agent_settled). fail is an error that ended
// it before pi ran it.
func (c *session) endTurn(seq int64, aborted bool, fail string) {
	c.emitMu.Lock()
	c.mu.Lock()
	if !c.running || c.turnClosed {
		c.mu.Unlock()
		c.emitMu.Unlock()
		if seq > 0 {
			c.Note(seq, false)
			c.Ack()
		}
		return
	}
	c.running, c.echo, c.turnClosed = false, false, true
	ids := c.turnIDs
	c.turnIDs, c.accepted = nil, nil
	res := cli.TurnEnded{Text: c.lastText, Reason: "success", Duration: time.Since(c.turnStart), Turns: c.turns}
	switch {
	case fail != "":
		res.IsError, res.Reason, res.Text = true, "error", fail
	case aborted:
		res.Reason = "interrupted"
	case c.errText != "":
		res.IsError, res.Reason, res.Text = true, "error", c.errText
	}
	if len(c.usage) > 0 {
		res.Usage = &tokens.Report{Session: c.sid, Scope: tokens.PerTurn, Models: c.usage}
	}
	c.usage = nil
	c.mu.Unlock()
	for _, id := range ids {
		c.emit(0, cli.Delivery{MessageID: id, State: cli.Completed})
	}
	c.emit(seq, res)
	c.emitMu.Unlock()
	c.next()
}

// CancelMessage takes back a message still in Fyr's queue.
func (c *session) CancelMessage(_ context.Context, uuid string) (bool, error) {
	c.mu.Lock()
	for i, q := range c.queue {
		if q.id == uuid {
			c.queue = append(c.queue[:i], c.queue[i+1:]...)
			c.mu.Unlock()
			c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Cancelled})
			return true, nil
		}
	}
	c.mu.Unlock()
	return false, nil
}

// Interrupt aborts the run; pi answers once it is idle.
func (c *session) Interrupt(ctx context.Context) error {
	_, err := c.command(ctx, cli.Msg{"type": "abort"})
	return err
}

// SetModel switches the session's model ("<provider>/<id>").
func (c *session) SetModel(ctx context.Context, model string) error {
	p, id, ok := strings.Cut(model, "/")
	if !ok {
		return fmt.Errorf("pi: a model is <provider>/<id>, not %q", model)
	}
	if _, err := c.command(ctx, cli.Msg{"type": "set_model", "provider": p, "modelId": id}); err != nil {
		return err
	}
	c.mu.Lock()
	c.model = model
	c.mu.Unlock()
	return nil
}

// Close ends the session once its run and Fyr's queue are done: pi ends
// when its input closes.
func (c *session) Close() error {
	c.mu.Lock()
	c.closed = true
	now := !c.running && len(c.queue) == 0
	c.mu.Unlock()
	if now {
		return c.Pipe().CloseInput()
	}
	return nil
}

func (c *session) Kill() {
	c.mu.Lock()
	c.killed = true
	c.mu.Unlock()
	c.Pipe().Kill()
}

func (c *session) read() {
	for {
		line, seq, err := c.Pipe().ReadLine()
		if err != nil {
			break
		}
		c.Logf("<<", line)
		var m cli.Msg
		if json.Unmarshal(line, &m) != nil {
			c.Note(seq, false)
			c.Ack()
			continue
		}
		if !c.handle(m, seq) {
			c.Note(seq, false)
			c.Ack()
		}
	}
	c.err = c.Pipe().Wait()
	close(c.readDone)
	c.pmu.Lock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.pmu.Unlock()
	c.mu.Lock()
	c.closed = true
	asks := c.openAsks
	c.openAsks = map[string]bool{}
	var lost []string
	for _, q := range c.queue {
		if q.id != "" {
			lost = append(lost, q.id)
		}
	}
	c.queue = nil
	c.mu.Unlock()
	if c.h.Cancel != nil {
		for id := range asks {
			c.h.Cancel(id)
		}
	}
	_ = lost // the engine reads unread messages as lost when the process ends (V0.33)
	close(c.out)
	if c.spec.Cleanup != nil {
		c.spec.Cleanup()
	}
	close(c.done)
}

// handle reads one line of pi; true when it went out as events (the
// consumer acks it).
func (c *session) handle(m cli.Msg, seq int64) bool {
	typ, _ := m["type"].(string)
	switch typ {
	case "response":
		id, _ := m["id"].(string)
		c.pmu.Lock()
		ch, ok := c.pending[id]
		delete(c.pending, id)
		c.pmu.Unlock()
		if ok {
			a := answer{}
			if s, _ := m["success"].(bool); !s {
				e, _ := m["error"].(string)
				a.err = errors.New(cli.ErrText(e, "pi refused "+fmt.Sprint(m["command"])))
			} else {
				a.data, _ = m["data"].(map[string]any)
			}
			ch <- a
		}
		return false
	case "extension_ui_request":
		c.uiRequest(m, seq)
		return false
	case "agent_start":
		c.emitMu.Lock()
		c.mu.Lock()
		unsolicited := !c.running
		if unsolicited {
			// A run pi started by itself: a turn of its own.
			c.running, c.echo, c.turnClosed = true, false, false
			c.turnIDs = nil
			c.resetTurnLocked()
		}
		c.mu.Unlock()
		if unsolicited {
			c.emit(seq, cli.TurnStarted{})
			c.emitMu.Unlock()
			return true
		}
		c.emitMu.Unlock()
		return false
	case "turn_start":
		c.mu.Lock()
		c.turns++
		c.mu.Unlock()
		return false
	case "agent_settled":
		aborted, _ := m["aborted"].(bool)
		c.endTurn(seq, aborted, "")
		return true
	case "auto_retry_start":
		c.emit(seq, cli.Retry{Attempt: int(tokens.Num(m, "attempt")), Delay: time.Duration(tokens.Num(m, "delayMs")) * time.Millisecond,
			Error: str(m, "errorMessage")})
		return true
	case "message_end":
		msg, _ := m["message"].(map[string]any)
		return c.message(msg, seq)
	}
	return false
}

// message translates one finished message of pi.
func (c *session) message(msg cli.Msg, seq int64) bool {
	switch str(msg, "role") {
	case "assistant":
		var blocks []cli.Block
		text := ""
		content, _ := msg["content"].([]any)
		for _, x := range content {
			b, _ := x.(map[string]any)
			switch str(b, "type") {
			case "text":
				t := str(b, "text")
				text += t
				blocks = append(blocks, cli.Text{Text: t})
			case "thinking":
				blocks = append(blocks, cli.Thinking{})
			case "toolCall":
				args, _ := b["arguments"].(map[string]any)
				name, input := ToolCall(str(b, "name"), args)
				blocks = append(blocks, cli.ToolCall{ID: str(b, "id"), Name: name, Input: input})
			}
		}
		model := str(msg, "model")
		if p := str(msg, "provider"); p != "" && model != "" {
			model = p + "/" + model
		}
		u, _ := msg["usage"].(map[string]any)
		cnt := tokens.Count{Input: tokens.Num(u, "input"), Output: tokens.Num(u, "output"), CacheRead: tokens.Num(u, "cacheRead"),
			CacheWrite5m: tokens.Num(u, "cacheWrite"), Thinking: tokens.Num(u, "reasoning")}
		c.mu.Lock()
		if strings.TrimSpace(text) != "" {
			c.lastText = text
		}
		switch str(msg, "stopReason") {
		case "error":
			text, out := Notice(cli.ErrText(str(msg, "errorMessage"), "the model request failed"))
			c.errText = text
			if out {
				markSignedOut(c.spec.LoginDir)
			}
		default:
			c.errText = ""
		}
		if !cnt.Zero() && c.usage != nil {
			c.usage[model] = c.usage[model].Add(cnt)
		}
		c.mu.Unlock()
		if len(blocks) == 0 {
			return false
		}
		out := cli.Message{Role: cli.Assistant, ID: str(msg, "responseId"), Blocks: blocks}
		if !cnt.Zero() {
			out.Request = &cnt
		}
		c.emit(seq, cli.TurnStarted{}, out)
		return true
	case "toolResult":
		text := ""
		content, _ := msg["content"].([]any)
		for _, x := range content {
			b, _ := x.(map[string]any)
			if str(b, "type") == "text" {
				text += str(b, "text")
			}
		}
		isErr, _ := msg["isError"].(bool)
		c.emit(seq, cli.Message{Role: cli.User, Blocks: []cli.Block{cli.ToolResult{ToolUseID: str(msg, "toolCallId"), IsError: isErr, Text: text}}})
		return true
	case "user":
		c.emitMu.Lock()
		c.mu.Lock()
		if c.echo {
			c.echo = false // the run's own prompt
			c.mu.Unlock()
			c.emitMu.Unlock()
			return false
		}
		var id string
		if len(c.accepted) > 0 {
			id = c.accepted[0]
			c.accepted = c.accepted[1:]
		}
		c.mu.Unlock()
		if id == "" {
			c.emitMu.Unlock()
			return false
		}
		c.emit(seq, cli.Delivery{MessageID: id, State: cli.Started})
		c.emitMu.Unlock()
		return true
	}
	return false
}

// uiRequest answers an extension's dialog: Fyr's own ("fyr") by its kind;
// any other extension's is cancelled, since nobody sits at pi's UI.
func (c *session) uiRequest(m cli.Msg, seq int64) {
	id := str(m, "id")
	method := str(m, "method")
	if id == "" || (method != "input" && method != "select" && method != "confirm" && method != "editor") {
		return
	}
	c.Opened(id, seq)
	if method != "input" || str(m, "title") != "fyr" {
		c.reply(id, cli.Msg{"cancelled": true})
		return
	}
	var req map[string]any
	if json.Unmarshal([]byte(str(m, "placeholder")), &req) != nil {
		c.reply(id, cli.Msg{"value": ""})
		return
	}
	go func() {
		a := c.answer(id, req)
		b, _ := json.Marshal(a)
		c.reply(id, cli.Msg{"value": string(b)})
	}()
}

func (c *session) reply(id string, v cli.Msg) {
	v["type"], v["id"] = "extension_ui_response", id
	if c.Write(v) == nil {
		c.Answered(id)
	}
}

// checkpoints are what Initialize asked for; a reattached session, which
// does not initialize again, keeps Fyr's usual ones.
func (c *session) checkpoints() cli.Checkpoints {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cpSet {
		return c.cp
	}
	return cli.Checkpoints{BeforeTool: []string{"Bash"}, AfterTool: true, Stop: true, Compacted: true}
}

// answer is Fyr's answer to one of its extension's questions.
func (c *session) answer(id string, req map[string]any) cli.Msg {
	cp := c.checkpoints()
	switch str(req, "kind") {
	case "tool":
		raw := str(req, "tool")
		args, _ := req["input"].(map[string]any)
		tool, input := ToolCall(raw, args)
		callID := str(req, "id")
		note := ""
		if c.h.BeforeTool != nil && contains(cp.BeforeTool, tool) {
			v := c.h.BeforeTool(cli.ToolCheck{Tool: tool, Input: input, ToolUseID: callID})
			if v.Deny != "" {
				return cli.Msg{"allow": false, "reason": v.Deny}
			}
			note = v.Note
		}
		if c.asks(tool) && c.h.Permission != nil {
			c.mu.Lock()
			c.openAsks[id] = true
			c.mu.Unlock()
			r := c.h.Permission(cli.PermissionRequest{ID: id, Tool: tool, Input: input, ToolUseID: callID})
			c.mu.Lock()
			delete(c.openAsks, id)
			c.mu.Unlock()
			if !r.Allow {
				why := r.Message
				if why == "" {
					why = "The owner did not allow this tool call."
				}
				return cli.Msg{"allow": false, "reason": why}
			}
		}
		out := cli.Msg{"allow": true}
		if note != "" {
			out["note"] = note
		}
		return out
	case "after":
		if c.h.AfterTool != nil && cp.AfterTool {
			if n := c.h.AfterTool(cli.ToolDone{ToolUseID: str(req, "id")}); n != "" {
				return cli.Msg{"note": n}
			}
		}
	case "stop":
		if c.h.Stop != nil && cp.Stop {
			again, _ := req["again"].(bool)
			if r := c.h.Stop(cli.StopCheck{Again: again, LastText: str(req, "lastText")}); r != "" {
				return cli.Msg{"reason": r}
			}
		}
	case "compacted":
		if c.h.Compacted != nil && cp.Compacted {
			if n := c.h.Compacted(); n != "" {
				return cli.Msg{"note": n}
			}
		}
	}
	return cli.Msg{"allow": true}
}

// readOnly are the tools that only look.
var readOnly = map[string]bool{"Read": true, "Grep": true, "Glob": true, "LS": true,
	"list_mcp_resources": true, "list_mcp_resource_templates": true, "read_mcp_resource": true, "tool_search": true}

// asks says whether a tool call waits for the owner's approval. Pi has no
// permission modes of its own; Fyr's read as with claude: auto (the default)
// and the bypass modes ask nothing, acceptEdits asks before a command or an
// MCP tool, default and plan before anything that changes something. Fyr's
// own tools never ask (AllowedTools); its gates run before, in every mode.
func (c *session) asks(tool string) bool {
	for _, p := range c.spec.AllowedTools {
		if ok, _ := path.Match(p, tool); ok || p == tool {
			return false
		}
	}
	if readOnly[tool] {
		return false
	}
	switch strings.TrimSpace(c.spec.PermissionMode) {
	case "default", "plan":
		return true
	case "acceptEdits":
		return tool != "Edit" && tool != "Write"
	}
	return false
}

// ToolCall is a pi tool call as Fyr names it, so its gates, approvals and
// activity read it as they read claude's: bash is Bash with its command,
// read/edit/write name the file as file_path, grep is Grep, find is Glob,
// ls is LS. MCP tools are mcp__<server>__<tool> in pi as in claude.
func ToolCall(name string, args map[string]any) (string, map[string]any) {
	in := map[string]any{}
	for k, v := range args {
		in[k] = v
	}
	move := func(from, to string) {
		if v, ok := in[from]; ok {
			in[to] = v
			delete(in, from)
		}
	}
	switch name {
	case "bash":
		return "Bash", in
	case "read":
		move("path", "file_path")
		return "Read", in
	case "write":
		move("path", "file_path")
		return "Write", in
	case "edit":
		move("path", "file_path")
		if es, _ := in["edits"].([]any); len(es) > 0 {
			if e, _ := es[0].(map[string]any); e != nil {
				in["old_string"], in["new_string"] = e["oldText"], e["newText"]
			}
		}
		return "Edit", in
	case "grep":
		if v, ok := in["ignoreCase"]; ok {
			in["-i"] = v
		}
		return "Grep", in
	case "find":
		return "Glob", in
	case "ls":
		return "LS", in
	}
	return name, in
}

// prompt is a `prompt` command with Fyr's content blocks: its text, and its
// images as pi's {data, mimeType}.
func prompt(content []cli.Msg) cli.Msg {
	var text []string
	var images []cli.Msg
	for _, b := range content {
		switch b["type"] {
		case "text":
			if t, _ := b["text"].(string); t != "" {
				text = append(text, t)
			}
		case "image":
			src, _ := b["source"].(map[string]any)
			if src == nil {
				src = b
			}
			mt, _ := src["media_type"].(string)
			if mt == "" {
				mt, _ = src["mimeType"].(string)
			}
			if d, _ := src["data"].(string); d != "" && mt != "" {
				images = append(images, cli.Msg{"type": "image", "data": d, "mimeType": mt})
			}
		}
	}
	m := cli.Msg{"type": "prompt", "message": strings.Join(text, "\n\n")}
	if len(images) > 0 {
		m["images"] = images
	}
	return m
}

// slash: the message is a /command, which pi runs as a turn of its own.
func slash(content []cli.Msg) bool {
	for _, b := range content {
		if b["type"] == "text" {
			t, _ := b["text"].(string)
			return strings.HasPrefix(strings.TrimSpace(t), "/")
		}
	}
	return false
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func remove(xs []string, x string) []string {
	out := xs[:0:0]
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

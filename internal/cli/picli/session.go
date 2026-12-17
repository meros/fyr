package picli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/clikit"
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

type answer struct {
	data cli.Msg
	err  error
}

type session struct {
	*runner.Link
	h    cli.Handlers
	spec spec

	pending clikit.Pending[answer]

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
	queue      clikit.TurnQueue
	turnIDs    []string // the messages the turn took
	accepted   []string // steers the agent has not read yet
	closed     bool     // input closed: end after the turn
	exited     bool     // process output ended
	killed     bool
	openAsks   map[string]bool
	turnStart  time.Time
	turns      int
	lastText   string
	errText    string
	usage      map[string]tokens.Count
	turnClosed bool

	bg       sync.WaitGroup // prompt/steer/next goroutines tracked for clean shutdown
	readDone chan struct{}
	out      *clikit.Emitter[cli.Batch]
	done     chan struct{}
	err      error
}

func open(p runner.Pipe, s spec, h cli.Handlers, reattached bool) *session {
	c := &session{
		Link:     runner.NewLink(p, s.Log),
		h:        h,
		spec:     s,
		sid:      s.Session,
		model:    s.Model,
		told:     reattached && s.Session != "",
		openAsks: map[string]bool{},
		readDone: make(chan struct{}),
		out:      clikit.NewEmitter[cli.Batch](256),
		done:     make(chan struct{}),
	}
	if reattached {
		c.pending.SetCounter(1_000_000)
		c.running = s.Running
		c.queue.Load(s.Queued)
		if c.running {
			c.turnStart = time.Now()
		}
	}
	if reattached && !c.running && c.queue.Len() > 0 {
		c.bg.Add(1)
		go func() {
			defer c.bg.Done()
			c.next()
		}()
	}
	go c.read()
	return c
}

func (c *session) Events() <-chan cli.Batch { return c.out.Chan() }
func (c *session) Done() <-chan struct{}    { return c.done }
func (c *session) Err() error               { return c.err }

var _ cli.LinkedSession = (*session)(nil)

func (c *session) emit(seq int64, evs ...cli.Event) {
	if seq > 0 {
		c.Note(seq, true)
	}
	c.out.Send(cli.Batch{Events: evs, Seq: seq})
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
	id := "fyr-" + strconv.FormatInt(c.pending.Next(), 10)
	typ, _ := msg["type"].(string)
	ch, drop, ok := c.pending.Register(id)
	if !ok {
		return nil, fmt.Errorf("process exited before %s was answered", typ)
	}
	m := cli.Msg{"id": id}
	for k, v := range msg {
		m[k] = v
	}
	if err := c.Write(m); err != nil {
		drop()
		return nil, err
	}
	return func(ctx context.Context) (cli.Msg, error) {
		defer drop()
		select {
		case a, open := <-ch:
			if !open {
				return nil, fmt.Errorf("process exited before %s was answered", typ)
			}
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
	if c.closed || c.exited || clikit.IsClosed(c.readDone) {
		c.mu.Unlock()
		return errors.New("session input is closed")
	}
	if c.running && c.queue.Len() == 0 && !clikit.IsSlashCommand(content) {
		if uuid != "" {
			c.turnIDs = append(c.turnIDs, uuid)
			c.accepted = append(c.accepted, uuid)
		}
		c.mu.Unlock()
		msg := prompt(content)
		msg["streamingBehavior"] = "steer"
		wait, err := c.send(msg)
		if err != nil {
			if uuid != "" {
				c.mu.Lock()
				c.turnIDs = remove(c.turnIDs, uuid)
				c.accepted = remove(c.accepted, uuid)
				c.mu.Unlock()
			}
			return err
		}
		if uuid != "" {
			c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Accepted})
		}
		c.bg.Add(1)
		go func() {
			defer c.bg.Done()
			if _, err := wait(context.Background()); err != nil && uuid != "" && !clikit.IsClosed(c.readDone) {
				// pi refused it (the run ended meanwhile): it goes again as a prompt.
				c.emitMu.Lock()
				c.mu.Lock()
				if c.exited || clikit.IsClosed(c.readDone) {
					c.mu.Unlock()
					c.emitMu.Unlock()
					return
				}
				c.accepted = remove(c.accepted, uuid)
				c.turnIDs = remove(c.turnIDs, uuid)
				c.queue.PushFront(cli.QueuedMessage{ID: uuid, Content: content})
				c.mu.Unlock()
				c.emitMu.Unlock()
				c.next()
			}
		}()
		return nil
	}
	if c.running || c.queue.Len() > 0 {
		c.queue.Push(cli.QueuedMessage{ID: uuid, Content: content})
		c.mu.Unlock()
		if uuid != "" {
			c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Queued})
		}
		return nil
	}
	c.mu.Unlock()
	return c.startLocked(cli.QueuedMessage{ID: uuid, Content: content})
}

// startLocked starts a run with q's message; emitMu is held.
func (c *session) startLocked(q cli.QueuedMessage) error {
	c.mu.Lock()
	if c.exited || clikit.IsClosed(c.readDone) {
		c.mu.Unlock()
		return errors.New("session input is closed")
	}
	c.running, c.echo, c.turnClosed = true, true, false
	c.turnIDs = nil
	if q.ID != "" {
		c.turnIDs = []string{q.ID}
	}
	c.resetTurnLocked()
	first := !c.told
	c.told = true
	sid, model := c.sid, c.model
	c.mu.Unlock()
	wait, err := c.send(prompt(q.Content))
	if err != nil {
		c.mu.Lock()
		c.running = false
		c.echo = false
		c.turnIDs = nil
		c.mu.Unlock()
		return err
	}
	evs := []cli.Event{cli.TurnStarted{}}
	if q.ID != "" {
		evs = append([]cli.Event{cli.Delivery{MessageID: q.ID, State: cli.Started}}, evs...)
	}
	if first && sid != "" {
		evs = append(evs, cli.SessionStarted{SessionID: sid, Model: model, Reads: cli.ReadsAtStep})
	}
	c.emit(0, evs...)
	c.bg.Add(1)
	go func() {
		defer c.bg.Done()
		res, err := wait(context.Background())
		d, _ := res["disposition"].(string)
		switch {
		case err != nil && clikit.IsClosed(c.readDone):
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
	if c.running || c.queue.Len() == 0 || c.exited || clikit.IsClosed(c.readDone) {
		closeNow := !c.running && c.queue.Len() == 0 && c.closed
		c.mu.Unlock()
		if closeNow {
			c.Pipe().CloseInput()
		}
		return
	}
	q, _ := c.queue.Pop()
	c.mu.Unlock()
	if err := c.startLocked(q); err != nil && q.ID != "" {
		c.emit(0, cli.Delivery{MessageID: q.ID, State: cli.Cancelled})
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
	c.emitMu.Lock()
	defer c.emitMu.Unlock()
	c.mu.Lock()
	if c.queue.Cancel(uuid) {
		c.mu.Unlock()
		c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Cancelled})
		return true, nil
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
	now := !c.running && c.queue.Len() == 0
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
	detached := false
	for {
		line, seq, err := c.Pipe().ReadLine()
		if err != nil {
			detached = errors.Is(err, runner.ErrDetached)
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
	c.pending.Close()
	c.out.Cancel()
	c.emitMu.Lock()
	c.mu.Lock()
	c.closed = true
	c.exited = true
	var asks map[string]bool
	if !detached {
		asks = c.openAsks
	}
	c.openAsks = map[string]bool{}
	_ = c.queue.Drain() // the engine reads unread messages as lost when the process ends (V0.33)
	c.mu.Unlock()
	c.emitMu.Unlock()
	if !detached && c.h.Cancel != nil {
		for id := range asks {
			c.h.Cancel(id)
		}
	}
	c.bg.Wait()
	c.emitMu.Lock()
	c.out.Close()
	c.emitMu.Unlock()
	if !detached && c.spec.Cleanup != nil {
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
		a := answer{}
		if s, _ := m["success"].(bool); !s {
			e, _ := m["error"].(string)
			a.err = errors.New(cli.ErrText(e, "pi refused "+fmt.Sprint(m["command"])))
		} else {
			a.data, _ = m["data"].(map[string]any)
		}
		c.pending.Resolve(id, a)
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
		c.emitMu.Lock()
		c.emit(seq, cli.Retry{Attempt: int(tokens.Num(m, "attempt")), Delay: time.Duration(tokens.Num(m, "delayMs")) * time.Millisecond,
			Error: str(m, "errorMessage")})
		c.emitMu.Unlock()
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
		c.emitMu.Lock()
		c.emit(seq, cli.TurnStarted{}, out)
		c.emitMu.Unlock()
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
		c.emitMu.Lock()
		c.emit(seq, cli.Message{Role: cli.User, Blocks: []cli.Block{cli.ToolResult{ToolUseID: str(msg, "toolCallId"), IsError: isErr, Text: text}}})
		c.emitMu.Unlock()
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
			if c.exited || clikit.IsClosed(c.readDone) {
				c.mu.Unlock()
				return cli.Msg{"allow": false, "reason": "The agent process ended."}
			}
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

// asks says whether a tool call waits for the owner's approval. Pi has no
// permission modes of its own; Fyr's read as with claude: auto (the default)
// and the bypass modes ask nothing, acceptEdits asks before a command or an
// MCP tool, default and plan before anything that changes something. Fyr's
// own tools never ask (AllowedTools); its gates run before, in every mode.
func (c *session) asks(tool string) bool {
	return clikit.NeedsPermission(c.spec.PermissionMode, tool, c.spec.AllowedTools)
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

package agycli

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// defaultUnsolicitedSettle is how long an unsolicited (reactive-wakeup) ACP
// turn waits after a text step's usage_update before flushing buffered text
// and closing the turn with a synthetic result (V0.agy-reactive-wakeup).
// Live agy sessions emit any subsequent tool_call or JSON-RPC stopReason
// response within ~250ms of usage_update; 1.5s leaves generous headroom while
// settling reactive wakeups promptly.
const defaultUnsolicitedSettle = 1500 * time.Millisecond

type queuedPrompt struct {
	uuid    string
	content []cli.Msg
}

// promptAnswer is a session/prompt's answer, for the prompt numbered gen.
type promptAnswer struct {
	gen uint64
	res cli.Msg
	seq int64
	err error
}

// SendUser enqueues a user message for the session's prompt worker and emits
// command_lifecycle ("queued") immediately when a turn is already running.
// An agent that steers (V0.agy-prompt-steer) gets a message sent during a
// turn at once, as another prompt: it is accepted, and read when the step
// the agent is on ends.
func (c *acpSession) SendUser(content []cli.Msg, uuid string) error {
	c.promptMu.Lock()
	defer c.promptMu.Unlock()
	c.mu.Lock()
	if c.inputClosed {
		c.mu.Unlock()
		return fmt.Errorf("session input is closed")
	}
	if c.canSteerLocked(content) {
		if !c.turnRunning {
			// A turn the agent started by itself, or one begun before a
			// restart: the steer becomes its prompt, and its answer ends it.
			c.turnRunning = true
			c.reattachActive = false
			c.unsolicitedActive = false
			c.unsolicitedInterrupted = false
			c.cancelSettleLocked()
			c.turnStart = time.Now()
		}
		gen := c.beginPromptLocked(uuid, true)
		sid := c.sessionID
		c.mu.Unlock()
		// Accepted before the write: the agent's answer to the prompt (and
		// the step that reads it) can only come after it, so "read" never
		// overtakes "accepted". A write that fails means the process is gone,
		// and the message ends lost as any unread one does.
		if uuid != "" {
			c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Accepted})
		}
		c.writePrompt(gen, sid, content, nil)
		c.signalWorker()
		return nil
	}
	busy := c.turnRunning || c.reattachActive || c.unsolicitedActive || len(c.queue) > 0
	c.queue = append(c.queue, queuedPrompt{uuid: uuid, content: content})
	c.mu.Unlock()
	if busy && uuid != "" {
		c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Queued})
	}
	c.signalWorker()
	return nil
}

// canSteerLocked: the message goes to the agent now, as a steer of the turn
// it runs (V0.agy-prompt-steer). Not behind a queued message (order), and
// not a /command, which the agent runs as a turn of its own.
func (c *acpSession) canSteerLocked(content []cli.Msg) bool {
	return c.steers && c.sessionID != "" && len(c.queue) == 0 && !slashCommand(content) &&
		(c.turnRunning || c.unsolicitedActive || c.reattachActive)
}

func slashCommand(content []cli.Msg) bool {
	for _, b := range content {
		if b["type"] == "text" {
			t, _ := b["text"].(string)
			return strings.HasPrefix(strings.TrimSpace(t), "/")
		}
	}
	return false
}

// beginPromptLocked numbers a prompt of the turn and makes it the newest,
// the one whose answer ends the turn. A steer's message is accepted until
// the agent's next step.
func (c *acpSession) beginPromptLocked(uuid string, steer bool) uint64 {
	c.promptGen++
	c.newest = c.promptGen
	if uuid != "" {
		c.turnCommands = append(c.turnCommands, uuid)
		if steer {
			c.accepted = append(c.accepted, uuid)
			// V0.agy-steer-read-idle: a model that waits on its tools
			// reads the steer at once, so its next output is the step
			// that read it; one writing a reply reads it after that step.
			c.stepEnded = c.betweenSteps
		}
	}
	return c.promptGen
}

// writePrompt writes prompt gen and brings its answer to the worker. The
// caller holds promptMu from numbering the prompt to here, so the newest
// number is the last prompt the agent got. onWritten runs once it is out: a
// turn is announced there, so an Interrupt reaches the agent after the
// prompt it cancels (V0.agy-interrupt-before-prompt).
func (c *acpSession) writePrompt(gen uint64, sid string, content []cli.Msg, onWritten func()) {
	wait, err := c.writeRequest("session/prompt", cli.Msg{
		"sessionId": sid,
		"prompt":    convertPromptBlocks(content),
	}, true)
	if err == nil && onWritten != nil {
		onWritten()
	}
	go func() {
		a := promptAnswer{gen: gen, err: err}
		if err == nil {
			a.res, a.seq, a.err = wait(context.Background())
		}
		select {
		case c.answers <- a:
		case <-c.workerDone:
		}
	}()
}

// releaseAccepted: the agent ended the step it was on and goes on, so it has
// read the steers it was given (V0.agy-prompt-steer).
func (c *acpSession) releaseAccepted() {
	c.mu.Lock()
	if !c.stepEnded || len(c.accepted) == 0 {
		c.mu.Unlock()
		return
	}
	ids := c.accepted
	c.accepted = nil
	c.stepEnded = false
	c.mu.Unlock()
	c.emitMu.Lock()
	for _, id := range ids {
		c.emit(0, cli.Delivery{MessageID: id, State: cli.Started})
	}
	c.emitMu.Unlock()
}

// CancelMessage withdraws a queued user message before it starts executing.
func (c *acpSession) CancelMessage(ctx context.Context, uuid string) (bool, error) {
	c.mu.Lock()
	for i, q := range c.queue {
		if q.uuid == uuid {
			c.queue = append(c.queue[:i], c.queue[i+1:]...)
			c.mu.Unlock()
			c.emit(0, cli.Delivery{MessageID: uuid, State: cli.Cancelled})
			return true, nil
		}
	}
	c.mu.Unlock()
	return false, nil
}

// Interrupt cancels the active turn via ACP `session/cancel`.
func (c *acpSession) Interrupt(ctx context.Context) error {
	c.mu.Lock()
	sid := c.sessionID
	wake := false
	if !c.turnRunning && (c.unsolicitedActive || c.reattachActive) {
		c.unsolicitedInterrupted = true
		c.armSettleLocked(c.settleDelay)
		wake = true
	}
	c.mu.Unlock()
	if wake {
		c.signalWorker()
	}
	if sid == "" {
		return nil
	}
	return c.notify("session/cancel", cli.Msg{"sessionId": sid})
}

// Close ends the session cleanly once any in-flight turn finishes.
// Closing runs on promptWorker so Close never blocks the Out() consumer.
func (c *acpSession) Close() error {
	c.mu.Lock()
	c.inputClosed = true
	c.mu.Unlock()
	select {
	case c.qCh <- struct{}{}:
	default:
	}
	return nil
}

// Kill immediately terminates the underlying process and closes stdout.
func (c *acpSession) Kill() {
	c.mu.Lock()
	c.inputClosed = true
	c.killed = true
	c.mu.Unlock()
	select {
	case c.qCh <- struct{}{}:
	default:
	}
	c.Pipe().Kill()
}

func (c *acpSession) signalWorker() {
	select {
	case c.qCh <- struct{}{}:
	default:
	}
}

// openToolLocked reports a tool of the current turn that has not finished:
// agy is waiting on it, not done (V0.agy-open-tool-settle).
func (c *acpSession) openToolLocked() bool {
	for id := range c.emittedTools {
		if !c.finishedTools[id] {
			return true
		}
	}
	return false
}

func (c *acpSession) armSettleLocked(d time.Duration) {
	c.settleGen++
	c.settleArmed = true
	c.settleDeadline = time.Now().Add(d)
}

func (c *acpSession) cancelSettleLocked() {
	if c.settleArmed {
		c.settleGen++
		c.settleArmed = false
		c.settleDeadline = time.Time{}
	}
}

func (c *acpSession) resetTurnMapsLocked() {
	c.emittedTools = map[string]bool{}
	c.finishedTools = map[string]bool{}
	c.rawNames = map[string]string{}
	c.toolNames = map[string]string{}
	c.toolDescs = map[string]bgTool{}
	for id, bt := range c.bgTools {
		c.emittedTools[id] = true
		c.toolDescs[id] = bt
	}
}

func (c *acpSession) promptWorker() {
	defer close(c.workerDone)
	var timer *time.Timer
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
		}
	}
	defer stopTimer()

	for {
		c.mu.Lock()
		if c.turnRunning {
			// A turn runs: wait for the newest prompt's answer. An older
			// prompt's answer (a steer superseded it) ends nothing.
			c.mu.Unlock()
			stopTimer()
			var a promptAnswer
			select {
			case a = <-c.answers:
			case <-c.readDone:
				a.err = fmt.Errorf("process exited")
			}
			if a.err != nil && isClosed(c.readDone) {
				// The process exited: read() closes Out and reports Err. A
				// result here would be a made-up one, and read() waits for this
				// worker before it closes Out (V0.review-hangs (9)).
				c.mu.Lock()
				c.turnRunning = false
				c.mu.Unlock()
				return
			}
			c.mu.Lock()
			if a.gen != c.newest {
				c.mu.Unlock()
				c.HandledSeq(a.seq)
				continue
			}
			c.mu.Unlock()
			if c.endTurn(a) {
				return
			}
			continue
		}
		if c.settleArmed {
			now := time.Now()
			if !now.Before(c.settleDeadline) {
				gen := c.settleGen
				c.mu.Unlock()
				stopTimer()
				c.finishUnsolicitedTurn(gen)
				continue
			}
			wait := time.Until(c.settleDeadline)
			c.mu.Unlock()
			stopTimer()
			timer = time.NewTimer(wait)
			select {
			case <-timer.C:
				continue
			case <-c.qCh:
				continue
			case <-c.readDone:
				return
			}
		}
		if c.reattachActive || c.unsolicitedActive {
			c.mu.Unlock()
			stopTimer()
			select {
			case <-c.qCh:
				continue
			case <-c.readDone:
				return
			}
		}
		if len(c.queue) == 0 {
			closed := c.inputClosed
			killed := c.killed
			sid := c.sessionID
			c.mu.Unlock()
			stopTimer()
			if closed {
				if !killed && sid != "" {
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					_, _ = c.request(ctx, "session/close", cli.Msg{"sessionId": sid})
					cancel()
				}
				_ = c.Pipe().CloseInput()
				return
			}
			select {
			case <-c.qCh:
				continue
			case <-c.readDone:
				return
			}
		}
		if isClosed(c.readDone) {
			// The process is gone: a queued prompt never starts, and it gets
			// no made-up result either.
			c.mu.Unlock()
			return
		}
		// Number and write the turn's prompt under promptMu (lock order
		// promptMu -> mu), as a steer is (V0.agy-prompt-steer).
		c.mu.Unlock()
		c.promptMu.Lock()
		c.mu.Lock()
		if len(c.queue) == 0 || c.turnRunning || c.reattachActive || c.unsolicitedActive {
			c.mu.Unlock()
			c.promptMu.Unlock()
			continue
		}
		item := c.queue[0]
		c.queue = c.queue[1:]
		c.turnRunning = true
		c.reattachActive = false
		c.unsolicitedActive = false
		c.unsolicitedInterrupted = false
		c.cancelSettleLocked()
		c.textBuf.Reset()
		c.turnText.Reset()
		c.resetTurnMapsLocked()
		sid := c.sessionID
		model := c.currentModel
		needInit := !c.initEmitted
		c.initEmitted = true
		reads := cli.ReadsAtTurnEnd
		if c.steers {
			reads = cli.ReadsAtStep
		}
		c.turnStart = time.Now()
		c.betweenSteps = false
		gen := c.beginPromptLocked(item.uuid, false)
		c.mu.Unlock()
		stopTimer()
		var startedOnce sync.Once
		started := func() {
			startedOnce.Do(func() {
				if item.uuid != "" {
					c.emit(0, cli.Delivery{MessageID: item.uuid, State: cli.Started}, cli.TurnStarted{})
				}
				if needInit && sid != "" {
					c.emit(0, cli.TurnStarted{}, cli.SessionStarted{SessionID: sid, Model: model, Reads: reads})
				}
			})
		}
		c.writePrompt(gen, sid, item.content, started)
		c.promptMu.Unlock()
	}
}

// endTurn closes the turn with its newest prompt's answer, and closes the
// session when its input is closed and nothing waits (true: the worker ends).
func (c *acpSession) endTurn(a promptAnswer) bool {
	// Flush any trailing assistant text, promote any still-open background
	// tools, and emit result atomically under emitMu so a subsequent
	// reactive-wakeup notification cannot interleave before result.
	c.mu.Lock()
	durMs := time.Since(c.turnStart).Milliseconds()
	sid := c.sessionID
	c.mu.Unlock()
	end := turnEnd{err: a.err, seq: a.seq, held: true, durMs: durMs, timed: true}
	if a.err == nil {
		end.stopReason, _ = a.res["stopReason"].(string)
		end.usage, _ = a.res["usage"].(map[string]any)
	}
	c.emitMu.Lock()
	c.mu.Lock()
	end.commands = c.turnCommands
	c.turnCommands = nil
	c.accepted = nil
	c.stepEnded = false
	c.takeTurnLocked(&end)
	c.turnRunning = false
	shouldClose := c.inputClosed && len(c.queue) == 0
	c.mu.Unlock()
	c.closeTurn(end)
	c.emitMu.Unlock()
	if shouldClose {
		if sid != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = c.request(ctx, "session/close", cli.Msg{"sessionId": sid})
			cancel()
		}
		_ = c.Pipe().CloseInput()
		return true
	}
	return false
}

func convertPromptBlocks(content []cli.Msg) []cli.Msg {
	out := make([]cli.Msg, 0, len(content))
	for _, blk := range content {
		switch blk["type"] {
		case "text":
			if t, _ := blk["text"].(string); t != "" {
				out = append(out, cli.Msg{"type": "text", "text": t})
			}
		case "image":
			if src, _ := blk["source"].(cli.Msg); src != nil {
				mt, _ := src["media_type"].(string)
				data, _ := src["data"].(string)
				if mt != "" && data != "" {
					out = append(out, cli.Msg{"type": "image", "mimeType": mt, "data": data})
				}
			} else if mt, _ := blk["mimeType"].(string); mt != "" {
				if data, _ := blk["data"].(string); data != "" {
					out = append(out, cli.Msg{"type": "image", "mimeType": mt, "data": data})
				}
			}
		}
	}
	if len(out) == 0 {
		out = append(out, cli.Msg{"type": "text", "text": ""})
	}
	return out
}

func (c *acpSession) emitAssistantText(text string, seq int64) {
	c.emitAssistant(seq, cli.Text{Text: text})
}

func (c *acpSession) flushAssistantText(seq int64) {
	c.mu.Lock()
	text := c.textBuf.String()
	c.textBuf.Reset()
	c.mu.Unlock()
	if strings.TrimSpace(text) == "" {
		return
	}
	c.emitAssistantText(text, seq)
}

// finishUnsolicitedTurn closes a reactive-wakeup turn (or a reattached
// reactive-wakeup turn) after its settle timer fires with no further ACP
// notifications or JSON-RPC stopReason response (V0.agy-reactive-wakeup).
func (c *acpSession) finishUnsolicitedTurn(gen uint64) {
	c.emitMu.Lock()
	c.mu.Lock()
	if c.turnRunning || !c.settleArmed || c.settleGen != gen || len(c.openPerms) > 0 {
		c.mu.Unlock()
		c.emitMu.Unlock()
		return
	}
	c.settleArmed = false
	c.settleDeadline = time.Time{}
	var end turnEnd
	if c.unsolicitedInterrupted {
		end.stopReason = "cancelled"
	}
	c.unsolicitedActive = false
	c.unsolicitedInterrupted = false
	c.reattachActive = false
	c.takeTurnLocked(&end)
	c.resetTurnMapsLocked()
	c.mu.Unlock()
	c.closeTurn(end)
	c.emitMu.Unlock()
	c.signalWorker()
}

// finishReattachedTurn completes an in-flight session/prompt that was started
// before fyrd restarted (V0.90) when its JSON-RPC response arrives on a
// reattached pipe with no local waiter in c.pending.
func (c *acpSession) finishReattachedTurn(resp rpcResp, seq int64) bool {
	stopReason, hasStop := resp.result["stopReason"].(string)
	c.emitMu.Lock()
	c.mu.Lock()
	active := (c.reattachActive || c.unsolicitedActive) && !c.turnRunning
	if !active || (!hasStop && resp.err == nil) {
		c.mu.Unlock()
		c.emitMu.Unlock()
		return false
	}
	c.cancelSettleLocked()
	end := turnEnd{stopReason: stopReason, seq: seq}
	if resp.err != nil {
		end.err = resp.err
	}
	end.usage, _ = resp.result["usage"].(map[string]any)
	c.takeTurnLocked(&end)
	c.resetTurnMapsLocked()
	c.unsolicitedActive = false
	c.unsolicitedInterrupted = false
	c.mu.Unlock()
	c.closeTurn(end)
	// Release promptWorker only after the result is on c.out, so any queued
	// follow-up turn starts strictly after it (V0.agy-reattach-queue).
	c.mu.Lock()
	c.reattachActive = false
	c.mu.Unlock()
	c.emitMu.Unlock()
	c.signalWorker()
	return true
}

// turnEnd is how a turn ended and what closing it emits: the prompt's
// answer (stopReason, usage) or err, the runner seq the result carries
// (held: read() already noted it), the queued command it completes, and
// its duration when timed. The three ways a turn ends (its prompt
// answered, an unsolicited turn settled, a turn begun before a restart
// answered on a reattached pipe) all close it with closeTurn.
type turnEnd struct {
	stopReason string
	usage      map[string]any
	err        error
	seq        int64
	held       bool
	commands   []string
	durMs      int64
	timed      bool

	// Filled by takeTurnLocked.
	text, full string
	added      []bgTool
	all        []cli.Task
}

// cancelled: the agent ended the turn because it was interrupted.
func (e turnEnd) cancelled() bool {
	return e.err == nil && (e.stopReason == "cancelled" || e.stopReason == "canceled")
}

// takeTurnLocked takes the turn's text not yet emitted and its whole text
// and, unless the turn failed or was cancelled, promotes its still-open
// tools to background tools. c.mu is held.
func (c *acpSession) takeTurnLocked(e *turnEnd) {
	e.text = c.textBuf.String()
	c.textBuf.Reset()
	e.full = c.turnText.String()
	c.turnText.Reset()
	if e.err == nil && !e.cancelled() {
		e.added, e.all = c.promoteOpenToolsLocked()
	}
}

// closeTurn emits the turn's trailing text, its new background tools, the
// completion of its command and its result. c.emitMu is held, so a
// reactive-wakeup notification cannot come between them.
func (c *acpSession) closeTurn(e turnEnd) {
	if strings.TrimSpace(e.text) != "" {
		c.emitAssistantText(e.text, 0)
	}
	if len(e.added) > 0 {
		c.emitBackgroundStarted(e.added, e.all)
	}
	for _, id := range e.commands {
		c.emit(0, cli.Delivery{MessageID: id, State: cli.Completed})
	}
	res := cli.TurnEnded{Text: e.full, Reason: "success"}
	switch {
	case e.err != nil:
		res.Reason, res.IsError, res.Text = "error", true, e.err.Error()
	case e.cancelled():
		res.Reason = "interrupted"
	}
	if e.usage != nil && e.err == nil {
		if r, ok := usage(e.usage); ok {
			res.Usage = &r
		}
	}
	if e.timed {
		res.Duration = time.Duration(e.durMs) * time.Millisecond
	}
	if e.held {
		c.emitHeld(e.seq, res)
	} else {
		c.emit(e.seq, res)
	}
}

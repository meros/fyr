package agent

import (
	"errors"
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/gitwt"
	"github.com/meros/fyr/internal/runner"
	"log"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/usage"
)

// A turn: the process's stream, read into observations on the host (runs,
// activity, tasks, the PR), and how a run ends.

func (m *Manager) read(s *session) {
	for b := range s.c.Events() {
		// V0.silent-stuck-result-order: the batch is output from now, before
		// its events are read. A tool result closes the open tool as it is
		// read; stamped only after, a check in between saw a live turn with
		// no open tool and the whole command's silence.
		m.mu.Lock()
		s.lastOut = time.Now()
		m.mu.Unlock()
		for _, e := range b.Events {
			m.on(s, e, b.Seq)
		}
		handled(s, b.Seq) // V0.90: a later fyrd does not get it again
		m.heard(s)        // V0.143
	}
	<-s.c.Done()
	m.endHolds(s, holdProcessGone) // V0.heavy-hold-in-call
	defer close(s.gone)
	if errors.Is(s.c.Err(), runner.ErrDetached) {
		// V0.90: detached during shutdown; the process lives on in the runner
		// for the next fyrd, so do not Forget, release its cgroup, or report exit.
		m.mu.Lock()
		m.closeSessionLocked(s)
		if m.sessions[s.thread] == s {
			delete(m.sessions, s.thread)
		}
		delete(m.tokens, s.token)
		for _, w := range s.results {
			close(w.ch)
		}
		s.results = nil
		for id, ch := range s.asks {
			close(ch)
			delete(s.asks, id)
		}
		for id, cancel := range s.judging {
			cancel()
			delete(s.judging, id)
		}
		m.mu.Unlock()
		if s.log != nil {
			s.log.Close()
		}
		return
	}
	m.flushPendingTaskEnds(s) // V0.task-end-once
	if p := pipeOf(s); p != nil {
		p.Forget() // V0.90: this fyrd saw the exit; the runner drops it
	}
	m.releaseCgroup(s) // V0.80
	m.mu.Lock()
	unresponsive := s.unresponsive
	m.closeSessionLocked(s)
	if m.sessions[s.thread] == s {
		delete(m.sessions, s.thread)
	}
	delete(m.tokens, s.token)
	live := s.live || len(s.asks) > 0 || len(s.judging) > 0
	bg := s.bg > 0
	for _, w := range s.results {
		close(w.ch)
	}
	s.results = nil
	for id, ch := range s.asks {
		close(ch)
		delete(s.asks, id)
	}
	for id, cancel := range s.judging {
		cancel()
		delete(s.judging, id)
	}
	restarting, closedIn := s.restarting, s.inputClosed
	stopping, byOwner := m.stopping, s.interrupt
	m.mu.Unlock()
	if s.log != nil {
		s.log.Close()
	}
	if restarting != "" {
		return // V0.143: restart observes it and delivers the unread messages
	}
	// V0.143: the messages Fyr held back because the input was closed were
	// never written: the next process of the session gets them. What was
	// written dies with the process (V0.33), as after a Stop.
	m.mu.Lock()
	var held []string
	isHeld := map[string]bool{}
	for id := range s.held {
		isHeld[id] = true
		if s.out[id] != "" {
			held = append(held, id)
		}
	}
	m.mu.Unlock()
	for _, id := range m.unread(s) {
		if !isHeld[id] {
			m.delivered(s, id, "lost")
		}
	}
	if closedIn && len(held) > 0 {
		var tasks []string
		if t, ok := m.host.Thread(s.thread); ok {
			tasks = runningTasks(t)
		}
		m.observe(s.thread, core.KindRestarted, core.RestartedArgs{Why: "its process ended with its input closed, so it never read the messages that wait", Tasks: tasks})
		go m.redeliver(s.thread, "", nil)
		return
	}
	// V0.33: the CLI's queue died with the process.
	for _, id := range m.unread(s) {
		m.delivered(s, id, "lost")
	}
	if !live && unresponsive {
		m.observe(s.thread, core.KindResponsive, nil)
	}
	if live || bg {
		msg := "The agent process exited during the run"
		if err := s.c.Err(); err != nil {
			msg += ": " + core.TruncHead(strings.TrimSpace(err.Error()), 600)
		}
		m.observe(s.thread, core.KindProcessLost, core.ProcessLostArgs{Message: msg, HostStopping: stopping, ByOwner: byOwner})
	}
}

// on handles one event of s's process; seq is the runner's number of the
// line it came in (0 without a runner).
func (m *Manager) on(s *session, ev cli.Event, seq int64) {
	switch e := ev.(type) {
	case cli.TurnStarted:
		// V0.stop-ends-background: only the main agent starts a turn. A
		// background subagent writes between turns too; read as a run, it put
		// the thread in Running and offered Stop, and the CLI's interrupt kills
		// every background task. The translator sends none for a subagent.
		m.turnStarted(s, false)
	case cli.RateLimit:
		m.observe(s.thread, core.KindProgress, nil) // V0.no-progress: the provider holds the run
		// V0.44: a free quota update between the host's reads.
		if len(e.Windows) > 0 && m.cfg.OnRateLimit != nil {
			if t, ok := m.host.Thread(s.thread); ok {
				m.cfg.OnRateLimit(m.cfg.Profile(t.Profile).ID, e)
			}
		}
	case cli.Delivery:
		m.mu.Lock()
		s.lifecycle = true
		m.mu.Unlock()
		switch e.State {
		case cli.Queued:
			m.delivered(s, e.MessageID, "queued")
		case cli.Accepted:
			// V0.agy-steer-reply-stored: a reply before this message is not
			// its answer; silence after it counts again.
			m.mu.Lock()
			s.answered = false
			m.mu.Unlock()
			m.delivered(s, e.MessageID, "accepted") // decision 0048
		case cli.Started:
			m.mu.Lock()
			s.answered = false            // V0.agy-steer-reply-stored
			queuedStarted(s, e.MessageID) // V0.usage-ledger
			m.mu.Unlock()
			// V0.agy-reattach-queue: a queued message that begins a new turn
			// after a previous result starts the run before the agent emits
			// its first tool call or text, so the thread never looks idle
			// while the model thinks.
			m.turnStarted(s, true)
			m.delivered(s, e.MessageID, "read")
		case cli.Completed:
			m.delivered(s, e.MessageID, "read")
		case cli.Cancelled:
			m.delivered(s, e.MessageID, "cancelled")
		}
	case cli.Retry:
		// V0.no-progress: the CLI waits on the provider and says so.
		m.observe(s.thread, core.KindProgress, nil)
	case cli.Commands:
		// V0.agy-skills-discovery: late available_commands_update notifications
		// reach the thread and folder command lists after Initialize.
		if m.cfg.OnCommands != nil {
			if cmds := filterCommands(e.Commands); len(cmds) > 0 {
				prof := s.profile
				if prof == "" && m.host != nil && m.cfg.Profile != nil {
					if t, ok := m.host.Thread(s.thread); ok {
						prof = m.cfg.Profile(t.Profile).ID
					}
				}
				m.cfg.OnCommands(s.thread, prof, s.cwd, cmds)
			}
		}
	case cli.BackgroundTasks:
		ks := taskList(e)
		for _, k := range ks {
			m.observe(s.thread, core.KindTask, core.TaskArgs{Task: k})
		}
		ids := make(map[string]bool, len(ks))
		m.mu.Lock()
		for _, k := range ks {
			if !s.bgEnded[k.ID] { // V0.bg-list-after-ended
				ids[k.ID] = true
			}
		}
		m.mu.Unlock()
		m.backgroundChanged(s, ids)
	case cli.TaskChanged:
		m.taskChanged(s, e)
	case cli.SessionStarted:
		m.mu.Lock()
		s.model = e.Model // V0.usage-ledger
		m.mu.Unlock()
		m.observe(s.thread, core.KindSession, core.SessionArgs{SessionID: e.SessionID, Model: e.Model, Reads: string(e.Reads)})
	case cli.Plan:
		// V0.agent-plan: the main agent's own steps, whatever CLI keeps them.
		a := core.PlanArgs{}
		for _, st := range e.Steps {
			a.Steps = append(a.Steps, core.PlanStep{Text: st.Text, Status: core.StepStatus(st.Status)})
		}
		m.observe(s.thread, core.KindPlan, a)
	case cli.Message:
		m.message(s, e)
	case cli.TurnEnded:
		m.turnEnded(s, e, seq)
	}
}

// taskChanged reads a task's event (SPEC 0.5 V0.16, V0.task-end-once).
func (m *Manager) taskChanged(s *session, e cli.TaskChanged) {
	k, ev, ok := taskFrom(e)
	if !ok {
		return
	}
	k.Tool = s.digest.taskTool(e.Task.ToolUseID)
	k.RemoteWait = k.Tool == "Bash" && core.RemoteWait(s.digest.taskCommand(e.Task.ToolUseID)) // V0.quiet-remote-wait
	byStop := false
	if ev == "ended" && k.Status == core.TaskStopped {
		m.mu.Lock()
		byStop = !s.stopAt.IsZero() && time.Since(s.stopAt) < stopWindow
		m.mu.Unlock()
	}
	var evs []core.Event
	if ev != "" {
		evs = append(evs, core.Event{Type: "task", Data: map[string]any{"kind": ev, "id": k.ID, "description": k.Description, "status": k.Status, "summary": k.Summary}})
	}
	switch {
	case e.Phase == cli.TaskStarted:
		m.clearTaskEnd(s, k.ID)
		m.observe(s.thread, core.KindTask, core.TaskArgs{Task: k, Log: evs, ByStop: byStop})
	case e.Phase == cli.TaskUpdated && ev == "ended":
		// V0.task-end-once: update Thread.Tasks and ByStop immediately, but
		// wait briefly for task_notification's real summary before writing a
		// summary-less "ended" line to the timeline.
		m.observe(s.thread, core.KindTask, core.TaskArgs{Task: k, ByStop: byStop})
		m.deferTaskEnd(s, k.ID, evs[0])
	case e.Phase == cli.TaskEnded:
		m.markTaskEndLogged(s, k.ID)
		m.observe(s.thread, core.KindTask, core.TaskArgs{Task: k, Log: evs, ByStop: byStop})
	default:
		m.observe(s.thread, core.KindTask, core.TaskArgs{Task: k, Log: evs, ByStop: byStop})
	}
	if ev == "ended" {
		// V0.bg-count-follows-ended: the CLI may send no
		// background_tasks_changed after the last one ends.
		m.mu.Lock()
		if s.bgEnded == nil {
			s.bgEnded = map[string]bool{}
		}
		s.bgEnded[k.ID] = true
		ids := make(map[string]bool, len(s.bgIDs))
		for id := range s.bgIDs {
			if id != k.ID {
				ids[id] = true
			}
		}
		changed := len(ids) != len(s.bgIDs)
		m.mu.Unlock()
		if changed {
			m.backgroundChanged(s, ids)
		}
	}
}

// clearTaskEnd resets pending/logged end state when a task starts (or resumes
// under the same id; V0.task-end-once).
func (m *Manager) clearTaskEnd(s *session, id string) {
	m.mu.Lock()
	if p := s.pendingTaskEnd[id]; p != nil {
		p.timer.Stop()
		delete(s.pendingTaskEnd, id)
	}
	delete(s.taskEndLogged, id)
	delete(s.bgEnded, id) // V0.agy-subagents: allow a resumed subagent to be counted again
	m.mu.Unlock()
}

// markTaskEndLogged cancels any deferred task_updated line for id and marks its
// ended event as emitted by task_notification (V0.task-end-once).
func (m *Manager) markTaskEndLogged(s *session, id string) {
	m.mu.Lock()
	if p := s.pendingTaskEnd[id]; p != nil {
		p.timer.Stop()
		delete(s.pendingTaskEnd, id)
	}
	if s.taskEndLogged == nil {
		s.taskEndLogged = map[string]bool{}
	}
	s.taskEndLogged[id] = true
	m.mu.Unlock()
}

// deferTaskEnd schedules a task_updated ended timeline event to flush after
// TaskEndGrace unless task_notification arrives first (V0.task-end-once).
func (m *Manager) deferTaskEnd(s *session, id string, ev core.Event) {
	m.mu.Lock()
	if s.taskEndLogged[id] {
		m.mu.Unlock()
		return
	}
	if prev := s.pendingTaskEnd[id]; prev != nil {
		prev.timer.Stop()
	}
	if s.pendingTaskEnd == nil {
		s.pendingTaskEnd = map[string]*pendingTaskEnd{}
	}
	p := &pendingTaskEnd{ev: ev}
	p.timer = time.AfterFunc(m.cfg.TaskEndGrace, func() { m.flushPendingTaskEnd(s, id, p) })
	s.pendingTaskEnd[id] = p
	m.mu.Unlock()
}

func (m *Manager) flushPendingTaskEnd(s *session, id string, p *pendingTaskEnd) {
	select {
	case <-m.quit:
		return
	default:
	}
	m.mu.Lock()
	if s.pendingTaskEnd[id] != p {
		m.mu.Unlock()
		return
	}
	delete(s.pendingTaskEnd, id)
	if s.taskEndLogged == nil {
		s.taskEndLogged = map[string]bool{}
	}
	s.taskEndLogged[id] = true
	m.mu.Unlock()
	m.observe(s.thread, core.KindTask, core.TaskArgs{Task: core.Task{ID: id}, Log: []core.Event{p.ev}})
}

// flushPendingTaskEnds emits any deferred task_updated ended events when the
// process stream ends so a task_updated-only end is never lost (V0.task-end-once).
func (m *Manager) flushPendingTaskEnds(s *session) {
	type item struct {
		id string
		ev core.Event
	}
	m.mu.Lock()
	var items []item
	for id, p := range s.pendingTaskEnd {
		p.timer.Stop()
		if s.taskEndLogged == nil {
			s.taskEndLogged = map[string]bool{}
		}
		s.taskEndLogged[id] = true
		items = append(items, item{id: id, ev: p.ev})
	}
	s.pendingTaskEnd = nil
	m.mu.Unlock()
	for _, it := range items {
		m.observe(s.thread, core.KindTask, core.TaskArgs{Task: core.Task{ID: it.id}, Log: []core.Event{it.ev}})
	}
}

// message reads one message of the conversation.
func (m *Manager) message(s *session, msg cli.Message) {
	if msg.Role == cli.User && msg.Synthetic {
		// The Stop hook's reason, echoed by the CLI (V0.37): never
		// logged; the forced turn starts here.
		m.mu.Lock()
		s.inForced = s.stopBlocked
		forced := s.inForced
		m.mu.Unlock()
		n := len(msg.PlainText())
		m.ovInject(s, n, n) // V0.usage-overhead: the Stop hook's reason
		if forced {
			// In stream order, so the client can show the forced turn's
			// text as one quiet line (V0.37).
			m.observe(s.thread, core.KindRecord, []core.Event{{Type: "view.forced", Data: map[string]any{}}})
		}
		return
	}
	m.noteCalls(s, msg) // V0.background-on-message
	if msg.Role == cli.Assistant {
		m.noteForced(s, msg)
	} else {
		m.toolResults(s, msg)
	}
	if !msg.FromSubagent() {
		m.noteLastText(s, msg)
	}
	m.ovMessage(s, msg) // V0.usage-overhead
	o := s.digest.feed(msg)
	m.mu.Lock()
	s.openTools = s.digest.open()
	m.mu.Unlock()
	d := core.DigestArgs{Activity: o.Activity, ActivityKind: o.ActivityKind, Summary: o.Summary, Subagents: o.Subagents, OpenBash: o.OpenBash, Log: []core.Event{{Type: "msg", Data: msg.LogData(logCut)}}}
	for _, u := range o.PRURLs {
		repo, n, _ := core.ParsePR(u)
		pr := core.PR{URL: u, Repo: repo, Number: n, State: core.PROpen, Checks: core.ChecksPending}
		d.PRs = append(d.PRs, pr)
		p := pr
		d.PR = &p
	}
	d.Issues = o.IssueURLs // V0.thread-issues
	m.observe(s.thread, core.KindDigest, d)
	m.noteRefusals(s, msg) // V0.133: after the message it explains
}

// logCut is where the log cuts a long tool result (images are kept: the
// filmstrip needs them).
const logCut = 20000

// turnEnded ends the run of a turn the CLI ended.
func (m *Manager) turnEnded(s *session, res cli.TurnEnded, seq int64) {
	m.meterResult(s, res, seq) // V0.usage-ledger: before anything else, a stray result too
	m.mu.Lock()
	ended := s.live
	interrupted := s.interrupt
	lastText := s.lastText
	s.live, s.interrupt, s.lastText, s.openTools = false, false, "", 0
	s.answered = false
	s.trigger = ""
	s.calls = nil
	m.mu.Unlock()
	s.digest.resetOpen()
	m.mu.Lock()
	noReports := !s.lifecycle
	restore := s.stopBlocked && !s.forcedWork
	summary := s.summary
	s.stopBlocked, s.inForced, s.forcedWork, s.summary = false, false, false, ""
	refresh := s.refresh && len(s.out) == 0 && s.bg == 0 // V0.133: after the background work
	m.mu.Unlock()
	if noReports {
		// An older CLI reports no delivery: its turn read every message.
		for _, id := range m.unread(s) {
			m.delivered(s, id, "read")
		}
	}
	m.dropAdopted(s) // V0.90
	if !ended {
		return // a stray result outside a turn
	}
	var f *core.Failure
	text := res.Text
	if text == "" {
		text = res.Reason
	}
	if res.IsError && !interrupted {
		f = &core.Failure{Class: classify(text), Message: core.TruncHead(firstLine(text), 300)}
	}
	if f == nil && !interrupted {
		// V0.quota-wait, V0.quota-wait-midturn: a provider can end the run
		// cleanly and write its out-of-quota notice as the turn's last
		// words (agy does). Check result first, then the final assistant
		// message after the last tool call so a mid-turn quota halt after
		// earlier prose is still recognized.
		notice := core.QuotaNotice(text)
		if notice == "" {
			notice = core.QuotaNotice(lastText)
		}
		if notice != "" {
			f = &core.Failure{Class: core.ClassQuota, Message: notice}
		}
	}
	m.mu.Lock()
	var due []chan cli.TurnEnded
	kept := s.results[:0]
	for _, w := range s.results {
		if w.msg != "" && s.out[w.msg] != "" {
			kept = append(kept, w) // its message is still queued
		} else {
			due = append(due, w.ch)
		}
	}
	s.results = kept
	m.mu.Unlock()
	for _, ch := range due {
		ch <- res
	}
	var dur any
	if res.Duration > 0 {
		dur = float64(res.Duration.Milliseconds())
	}
	data := map[string]any{"interrupted": interrupted, "durationMs": dur, "failure": f}
	end := core.RunEndedArgs{Failure: f, Git: gitwt.Facts(s.cwd), Data: data} // V0.59 (3): the git facts
	if restore {
		// V0.37: a forced turn that only updated the view keeps the
		// run's own last words as the summary.
		end.Summary = &summary
	}
	m.observe(s.thread, core.KindRunEnded, end)
	if refresh {
		m.mu.Lock()
		if m.sessions[s.thread] == s {
			delete(m.sessions, s.thread)
		}
		m.mu.Unlock()
		m.closeInput(s)
		m.refreshed(s)
		go m.feed(s.thread) // the next process takes what waits
		return
	}
	m.armIdle(s)
	go m.feed(s.thread) // the agent is idle: what waits starts a turn
}

// stopWindow is how long after an interrupt a task that ends as stopped
// counts as ended by it: the CLI kills them before it answers the
// interrupt, within milliseconds.
const stopWindow = 5 * time.Second

// noteForced marks a forced turn that did more than update the view.
func (m *Manager) noteForced(s *session, msg cli.Message) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !s.inForced || s.forcedWork {
		return
	}
	for _, b := range msg.Blocks {
		if c, ok := b.(cli.ToolCall); ok && !strings.HasPrefix(c.Name, "mcp__fyr__view_") && !upkeepTool(c.Name) {
			s.forcedWork = true
		}
	}
}

// upkeepTool is a change tool that keeps records current (V0.62): a forced
// turn that only called these did no new work.
func upkeepTool(name string) bool {
	switch strings.TrimPrefix(name, "mcp__fyr__") {
	case "change_update", "change_list":
		return true
	}
	return false
}

// refreshView makes the next process start with the thread's current
// live view flag: an idle process ends now, a running one after its run.
func (m *Manager) refreshView(threadID string) {
	m.mu.Lock()
	s := m.sessions[threadID]
	if s == nil {
		m.mu.Unlock()
		return
	}
	idle := !s.live && len(s.asks) == 0 && len(s.out) == 0 && s.bg == 0 // V0.133
	if idle {
		delete(m.sessions, threadID) // the next send starts a new process
	} else {
		s.refresh = true
	}
	m.mu.Unlock()
	if idle {
		m.closeInput(s)
		m.refreshed(s)
	}
}

// noteLastText records the main agent's latest assistant text after the last
// tool call in the current turn (V0.quota-wait-midturn).
func (m *Manager) noteLastText(s *session, msg cli.Message) {
	if len(msg.Blocks) == 0 {
		return
	}
	if msg.Role == cli.User {
		for _, b := range msg.Blocks {
			if _, ok := b.(cli.ToolResult); ok {
				m.mu.Lock()
				s.lastText = ""
				s.answered = false
				m.mu.Unlock()
				return
			}
		}
		return
	}
	var seg strings.Builder
	sawTool := false
	for _, b := range msg.Blocks {
		switch b := b.(type) {
		case cli.ToolCall:
			seg.Reset()
			sawTool = true
		case cli.Text:
			if strings.TrimSpace(b.Text) != "" {
				if seg.Len() > 0 {
					seg.WriteByte('\n')
				}
				seg.WriteString(b.Text)
			}
		}
	}
	if seg.Len() > 0 || sawTool {
		m.mu.Lock()
		s.lastText = seg.String()
		s.answered = seg.Len() > 0
		m.mu.Unlock()
	}
}

// turnStarted opens a run for a turn the CLI started without a send (or a
// queued prompt that began executing when prompted is true).
func (m *Manager) turnStarted(s *session, prompted bool) {
	m.mu.Lock()
	if s.live {
		m.mu.Unlock()
		return
	}
	s.live = true
	s.everLive = true
	s.lastText = ""
	s.answered = false
	if s.trigger == "" {
		s.trigger = usage.TriggerBackground // V0.usage-ledger: the CLI went on by itself
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	m.mu.Unlock()
	var args any
	if prompted {
		args = core.RunStartedArgs{Prompted: true}
	}
	m.observe(s.thread, core.KindRunStarted, args)
}

func (m *Manager) armIdle(s *session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopSessionTimerLocked(s, s.idle)
	s.idle = m.afterSessionLocked(s, m.cfg.IdleStop, func() {
		m.mu.Lock()
		// V0.133: not while the CLI has background work; the idle stop
		// is armed again when it ends (backgroundChanged).
		// V0.session-gone-test-flake: remove the session before closing its
		// input (as refreshView and refreshAfterBackground do), so a send
		// arriving right at idle stop starts a fresh process instead of
		// holding on the dying one.
		quiet := !s.closed && m.sessions[s.thread] == s && !s.live && !s.inputClosed && len(s.asks) == 0 && len(s.out) == 0 && s.bg == 0
		if quiet {
			delete(m.sessions, s.thread)
		}
		m.mu.Unlock()
		if quiet {
			m.closeInput(s) // V0.7: the next message resumes the session
		}
	})
}

// classify maps a result text to a failure class (SPEC 3.3). V0.quota-wait:
// the provider's out-of-quota notice is its own class, the one failure that
// is a wait rather than the owner's move.
func classify(text string) string {
	if core.QuotaNotice(text) != "" {
		return core.ClassQuota
	}
	// V0.overload-retry: the provider's own passing trouble is a wait too.
	if core.OverloadNotice(text) != "" {
		return core.ClassOverloaded
	}
	l := strings.ToLower(text)
	switch {
	case strings.Contains(l, "auth") || strings.Contains(l, "401") || strings.Contains(l, "login"):
		return "auth"
	case strings.Contains(l, "mcp"):
		return "mcp"
	case strings.Contains(l, "api error") || strings.Contains(l, "overloaded") || strings.Contains(l, "rate limit") || strings.Contains(l, "529") || strings.Contains(l, "500"):
		return core.ClassAPI
	}
	return "error"
}

// toolResults reports the tool calls msg ends (V0.209). The stream carries
// every result, a failed or cancelled call's and a subagent's too.
func (m *Manager) toolResults(s *session, msg cli.Message) {
	for _, b := range msg.Blocks {
		if r, ok := b.(cli.ToolResult); ok {
			m.toolDone(s, r.ToolUseID)
		}
	}
}

func copyMap(m map[string]any) map[string]any {
	c := make(map[string]any, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// closeInput closes the process's stdin: the CLI ends its session and exits
// once it has no background work left (V0.7, V0.133).
func (m *Manager) closeInput(s *session) {
	m.mu.Lock()
	s.inputClosed = true
	m.mu.Unlock()
	s.c.Close()
}

// RefreshGrace is how long a refresh that waited for background work waits
// after the last task ends before it closes the input (V0.133). The CLI
// reports its tasks gone and then at once starts a turn on its own to read
// their output; closing the input in between refuses that turn's tool
// calls. A turn that starts in the grace ends with the refresh instead.
var RefreshGrace = 2 * time.Second

// backgroundChanged takes the CLI's count of running background tasks
// (V0.133). When the last one ends between turns, the refresh (after
// RefreshGrace) or the idle stop that waited for it goes ahead.
func (m *Manager) backgroundChanged(s *session, ids map[string]bool) {
	m.mu.Lock()
	s.bgIDs, s.bg = ids, len(ids)
	settle := len(ids) == 0 && !s.live && !s.inputClosed
	refresh := settle && s.refresh && len(s.out) == 0 && len(s.asks) == 0
	if refresh {
		m.stopSessionTimerLocked(s, s.refreshTimer)
		s.refreshTimer = m.afterSessionLocked(s, RefreshGrace, func() { m.refreshAfterBackground(s) })
	}
	m.mu.Unlock()
	if !refresh && settle {
		m.armIdle(s)
	}
}

// refreshAfterBackground ends the process for its refresh when it is still
// quiet after RefreshGrace: no turn, no background task, nothing unread or
// asked, the input open and the session the thread's.
func (m *Manager) refreshAfterBackground(s *session) {
	m.mu.Lock()
	ok := s.bg == 0 && !s.live && !s.inputClosed && s.refresh && len(s.out) == 0 && len(s.asks) == 0 && m.sessions[s.thread] == s
	if ok {
		delete(m.sessions, s.thread)
	}
	m.mu.Unlock()
	if ok {
		m.closeInput(s)
		m.refreshed(s)
		go m.feed(s.thread) // the next process takes what waits
	}
}

// RejectText starts the text claude 2.1.322 writes for a tool call it
// cancels without asking Fyr, for one when its input is closed. Fyr's own
// denials say something else (decisions.go), so this text is never the
// owner (V0.133).
const RejectText = "The user doesn't want to take this action right now"

// noteRefusals records each tool call the CLI refused with RejectText as a
// tool.refused event, so the thread says what happened instead of the
// agent's "stopped at your request".
func (m *Manager) noteRefusals(s *session, msg cli.Message) {
	var evs []core.Event
	m.mu.Lock()
	if s.tools == nil {
		s.tools = map[string]string{}
	}
	for _, b := range msg.Blocks {
		switch b := b.(type) {
		case cli.ToolCall:
			if b.ID != "" {
				s.tools[b.ID] = b.Name
			}
		case cli.ToolResult:
			name := s.tools[b.ToolUseID]
			delete(s.tools, b.ToolUseID)
			if !b.IsError {
				continue
			}
			if text, _ := b.Content().(string); !strings.HasPrefix(text, RejectText) {
				continue
			}
			why := "The agent CLI refused this tool call without asking Fyr; not the owner."
			if s.inputClosed {
				why = "Fyr had closed the agent's input, so the CLI could not ask for permission and refused this tool call; not the owner."
			}
			d := map[string]any{"tool": name, "toolUseId": b.ToolUseID, "why": why}
			if msg.FromSubagent() {
				d["subagent"] = true
			}
			evs = append(evs, core.Event{Type: "tool.refused", Data: d})
		}
	}
	closed := s.inputClosed
	m.mu.Unlock()
	for _, e := range evs {
		log.Printf("thread %s: the CLI refused %v without asking Fyr (input closed: %v)", s.thread, e.Data.(map[string]any)["tool"], closed)
	}
	if len(evs) > 0 {
		m.observe(s.thread, core.KindRecord, evs)
	}
}

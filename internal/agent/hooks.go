package agent

import (
	"github.com/meros/fyr/internal/cli"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
)

// The hooks of the CLI, and the agent feed's delivery through them.

// The agent feed's delivery (decision 0020 part 5, #47): the thread's
// notice queue reaches the agent here and nowhere else.

// take takes the notices due at a point.
func (m *Manager) take(s *session, threadID string, at core.Point) []core.Notice {
	a := core.FeedTake{At: at}
	if s != nil {
		a.View, a.Changes = s.viewTools, s.changeTools
	}
	out, err := m.host.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindFeedTake, Thread: threadID, Args: a})
	if err != nil {
		return nil
	}
	ns, _ := out.([]core.Notice)
	return ns
}

// feed delivers to an idle agent: every pending notice in one message that
// starts a turn, when one of them may wake it (not on a settled or archived
// thread). A running agent takes them in its hooks, or here after its run.
func (m *Manager) feed(threadID string) error {
	if m.holdFeed(threadID) { // V0.freeze-all: the notices wait for the thaw
		return nil
	}
	m.mu.Lock()
	s := m.sessions[threadID]
	// V0.goal-rules: at shutdown the notices stay queued for the next fyrd; a
	// start now would fail and hide how the run ended.
	busy := m.closing || m.starting[threadID] != nil || (s != nil && (s.live || len(s.out) > 0))
	m.mu.Unlock()
	if busy {
		return nil
	}
	ns := m.take(s, threadID, core.AtIdle)
	if len(ns) == 0 {
		return nil
	}
	return m.sendAs(threadID, core.Effect{Kind: core.EffectSend, Text: core.NoticeText(ns)}, nil, noticeTrigger(ns))
}

// handlers are the callbacks of s's process. The feed's notices are for
// the thread's own agent (#49): a callback that names a subagent (the CLI
// names the subagent of a tool call made inside one) takes nothing and
// leaves the queue as it is; it gets only what waits for that subagent
// (V0.subagent-admission). The check covers the Stop too. A subagent's stop
// is SubagentStop.
func (m *Manager) handlers(s *session) cli.Handlers {
	return cli.Handlers{
		Permission: func(r cli.PermissionRequest) cli.PermissionReply { return m.permission(s, r) },
		Cancel:     func(reqID string) { m.cancelRequest(s, reqID) },
		BeforeTool: func(c cli.ToolCheck) cli.Verdict {
			m.subagentSeen(s, c.Agent)
			return m.beforeTool(s, c)
		},
		AfterTool: func(d cli.ToolDone) string {
			m.subagentSeen(s, d.Agent)
			m.toolDone(s, d.ToolUseID)
			if d.Agent != "" {
				return m.subagentNote(s, d.Agent)
			}
			return m.toolHook(s)
		},
		Stop: func(c cli.StopCheck) string {
			m.subagentSeen(s, c.Agent)
			if c.Agent != "" {
				return ""
			}
			return m.stopHook(s, c)
		},
		SubagentStop: func(agent string) { m.subagentStopped(s, agent) },
		Compacted:    func() string { return m.compactHook(s) },
	}
}

// beforeTool checks a tool call before it runs: the merge gate and the
// heavy-job gate deny, a nudge goes with it.
func (m *Manager) beforeTool(s *session, c cli.ToolCheck) cli.Verdict {
	if r := core.Gate(c.Tool, c.Input); r != "" {
		return cli.Verdict{Deny: r}
	}
	m.mu.Lock()
	onBash, jobHint := m.cfg.OnBash, m.cfg.JobHint
	m.mu.Unlock()
	var notes []string
	cmd, _ := c.Input["command"].(string)
	if c.Tool == "Bash" && cmd != "" && onBash != nil && s != nil {
		bg, _ := c.Input["run_in_background"].(bool)
		// V0.heavy-hold-in-call: the answer may wait until the command is
		// admitted; the owner's message, Stop or the process's end ends it.
		held := c.ToolUseID
		if c.Agent != "" {
			held = "" // a subagent's call is never moved to the background
		}
		ctx, done := m.holdCall(s, held)
		a := onBash(BashCall{Ctx: ctx, Thread: s.thread, Command: cmd, ToolUse: c.ToolUseID, Background: bg, Subagent: c.Agent != "", Agent: c.Agent, AgentType: c.AgentType})
		done(a.Deny == "")
		if a.Deny != "" {
			return cli.Verdict{Deny: a.Deny}
		}
		if a.Note != "" {
			notes = append(notes, a.Note)
		}
	}
	if n := core.GateNudge(c.Tool, c.Input); n != "" { // V0.143
		notes = append(notes, n)
	}
	if c.Tool == "Bash" && cmd != "" && jobHint != nil && s != nil {
		if n := jobHint(s.thread, cmd); n != "" { // V0.job-limits
			notes = append(notes, n)
		}
	}
	return cli.Verdict{Note: strings.Join(notes, "\n")}
}

// subagentSeen notes a subagent a hook named as running.
func (m *Manager) subagentSeen(s *session, agent string) {
	if s == nil || agent == "" {
		return
	}
	m.mu.Lock()
	if s.subs == nil {
		s.subs = map[string]bool{}
	}
	s.subs[agent] = true
	m.mu.Unlock()
}

// subagentStopped hears a SubagentStop: what waited for it goes to the
// thread's agent (V0.subagent-admission).
func (m *Manager) subagentStopped(s *session, agent string) {
	if s == nil || agent == "" {
		return
	}
	m.mu.Lock()
	delete(s.subs, agent)
	end := m.cfg.OnSubagentEnd
	m.mu.Unlock()
	if end != nil {
		go end(s.thread, agent) // never on the stream's goroutine: it may wake the thread
	}
}

// subagentNote gives a subagent's tool call what waits for that subagent.
func (m *Manager) subagentNote(s *session, agent string) string {
	m.mu.Lock()
	f := m.cfg.SubagentNote
	m.mu.Unlock()
	if f == nil || s == nil {
		return ""
	}
	return f(s.thread, agent)
}

// stopHook answers the Stop hook (SPEC 0.5 V0.37): the feed's stop notices
// (the upkeep of the view and the changes) block the Stop once per run, in
// one reason, never while background work runs.
func (m *Manager) stopHook(s *session, c cli.StopCheck) string {
	t, ok := m.host.Thread(s.thread)
	if !ok {
		return ""
	}
	m.mu.Lock()
	blocked := s.stopBlocked
	m.mu.Unlock()
	if blocked || c.Again || c.Background+t.RunningTasks() > 0 {
		return ""
	}
	ns := m.take(s, s.thread, core.AtStop)
	if len(ns) == 0 {
		return ""
	}
	summary := firstLine(c.LastText)
	if summary == "" {
		summary = t.Summary
	}
	m.mu.Lock()
	s.stopBlocked, s.summary, s.inForced, s.forcedWork = true, summary, false, false
	m.mu.Unlock()
	reasons := make([]string, len(ns))
	for i, n := range ns {
		reasons[i] = n.What
	}
	return strings.Join(reasons, "\n")
}

// toolHook answers the PostToolUse hook: the notices due at a tool call
// (the wake and next ones, and the upkeep reminders, V0.52) as context.
func (m *Manager) toolHook(s *session) string {
	ns := m.take(s, s.thread, core.AtTool)
	if len(ns) == 0 {
		return ""
	}
	nt := core.NoticeText(ns)
	m.ovInject(s, len(nt), len(nt)) // V0.usage-overhead
	return nt
}

// checkpoints are what a process asks its CLI for at start: the merge
// gate before a Bash call and the subagents' stop always, and the agent
// feed's Stop and after-tool checks and the context after a compaction
// (V0.96) only for a process with Fyr's tools, so other processes get no
// extra round trip.
func checkpoints(feed bool) cli.Checkpoints {
	// V0.heavy-hold-in-call: the gate may hold a call until it is admitted;
	// the CLI's own timeout for it is longer.
	return cli.Checkpoints{BeforeTool: []string{"Bash"}, BeforeToolTimeout: GateHookTimeout * time.Second,
		SubagentStop: true, Stop: feed, AfterTool: feed, Compacted: feed}
}

// compactHook answers the SessionStart hook after a compaction (SPEC V0.96
// (5)): one line per open change, so the agent keeps the changes' ids.
func (m *Manager) compactHook(s *session) string {
	t, ok := m.host.Thread(s.thread)
	if !ok {
		return ""
	}
	return core.OpenChangesText(&t)
}

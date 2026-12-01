package agent

import (
	"fmt"
	"github.com/meros/fyr/internal/cli"
	"strings"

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
	m.mu.Lock()
	s := m.sessions[threadID]
	busy := m.starting[threadID] != nil || (s != nil && (s.live || len(s.out) > 0))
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

// hook answers a hook callback of s's process by its callback id. The
// feed's notices are for the thread's own agent (#49): a hook input that
// names a subagent (the CLI adds agent_id and agent_type to the input of a
// tool call made inside one) takes nothing and leaves the queue as it is;
// it gets only what waits for that subagent (V0.subagent-admission). The
// check covers the Stop hook too. A subagent's stop is SubagentStop.
func (m *Manager) hook(s *session, id string, in cli.Msg) cli.Msg {
	sub, _ := in["agent_id"].(string)
	if id == "substop" {
		m.subagentStopped(s, sub)
		return nil
	}
	m.subagentSeen(s, sub)
	switch id {
	case "view", "viewnudge":
		if id == "viewnudge" {
			u, _ := in["tool_use_id"].(string)
			m.toolDone(s, u)
		}
		if sub != "" {
			if id == "viewnudge" {
				return m.subagentNote(s, sub)
			}
			return nil
		}
		if id == "view" {
			return m.stopHook(s, in)
		}
		return m.toolHook(s)
	case "compact":
		return m.compactHook(s)
	}
	name, _ := in["tool_name"].(string)
	ti, _ := in["tool_input"].(map[string]any)
	if r := core.Gate(name, ti); r != "" {
		return cli.Msg{"hookSpecificOutput": cli.Msg{"hookEventName": "PreToolUse",
			"permissionDecision": "deny", "permissionDecisionReason": r}}
	}
	m.mu.Lock()
	onBash, jobHint := m.cfg.OnBash, m.cfg.JobHint
	m.mu.Unlock()
	var notes []string
	if c, _ := ti["command"].(string); name == "Bash" && c != "" && onBash != nil && s != nil {
		u, _ := in["tool_use_id"].(string)
		bg, _ := ti["run_in_background"].(bool)
		typ, _ := in["agent_type"].(string)
		// V0.heavy-hold-in-call: the answer may wait until the command is
		// admitted; the owner's message, Stop or the process's end ends it.
		held := u
		if sub != "" {
			held = "" // a subagent's call is never moved to the background
		}
		ctx, done := m.holdCall(s, held)
		a := onBash(BashCall{Ctx: ctx, Thread: s.thread, Command: c, ToolUse: u, Background: bg, Subagent: sub != "", Agent: sub, AgentType: typ})
		done(a.Deny == "")
		if a.Deny != "" {
			return cli.Msg{"hookSpecificOutput": cli.Msg{"hookEventName": "PreToolUse",
				"permissionDecision": "deny", "permissionDecisionReason": a.Deny}}
		}
		if a.Note != "" {
			notes = append(notes, a.Note)
		}
	}
	if n := core.GateNudge(name, ti); n != "" { // V0.143
		notes = append(notes, n)
	}
	if c, _ := ti["command"].(string); name == "Bash" && c != "" && jobHint != nil && s != nil {
		if n := jobHint(s.thread, c); n != "" { // V0.job-limits
			notes = append(notes, n)
		}
	}
	if len(notes) > 0 {
		return cli.Msg{"hookSpecificOutput": cli.Msg{"hookEventName": "PreToolUse", "additionalContext": strings.Join(notes, "\n")}}
	}
	return nil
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
func (m *Manager) subagentNote(s *session, agent string) cli.Msg {
	m.mu.Lock()
	f := m.cfg.SubagentNote
	m.mu.Unlock()
	if f == nil || s == nil {
		return nil
	}
	n := f(s.thread, agent)
	if n == "" {
		return nil
	}
	return cli.Msg{"hookSpecificOutput": cli.Msg{"hookEventName": "PostToolUse", "additionalContext": n}}
}

// stopHook answers the Stop hook (SPEC 0.5 V0.37): the feed's stop notices
// (the upkeep of the view and the changes) block the Stop once per run, in
// one reason, never while background work runs.
func (m *Manager) stopHook(s *session, in cli.Msg) cli.Msg {
	t, ok := m.host.Thread(s.thread)
	if !ok {
		return nil
	}
	bg, _ := in["background_tasks"].([]any)
	active, _ := in["stop_hook_active"].(bool)
	m.mu.Lock()
	blocked := s.stopBlocked
	m.mu.Unlock()
	if blocked || active || len(bg)+t.RunningTasks() > 0 {
		return nil
	}
	ns := m.take(s, s.thread, core.AtStop)
	if len(ns) == 0 {
		return nil
	}
	summary := firstLine(fmt.Sprint(orNil(in["last_assistant_message"])))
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
	return cli.Msg{"decision": "block", "reason": strings.Join(reasons, "\n")}
}

// toolHook answers the PostToolUse hook: the notices due at a tool call
// (the wake and next ones, and the upkeep reminders, V0.52) as context.
func (m *Manager) toolHook(s *session) cli.Msg {
	ns := m.take(s, s.thread, core.AtTool)
	if len(ns) == 0 {
		return nil
	}
	nt := core.NoticeText(ns)
	m.ovInject(s, len(nt), len(nt)) // V0.usage-overhead
	return cli.Msg{"hookSpecificOutput": cli.Msg{"hookEventName": "PostToolUse", "additionalContext": nt}}
}

func orNil(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// initHooks is what a process registers at start: the merge gate and the
// subagents' stop always,
// and the agent feed's Stop and PostToolUse hooks and the SessionStart
// hook after a compaction (V0.96) only for a process with
// Fyr's tools, so other processes get no extra round trip.
func initHooks(feed bool) cli.Msg {
	// V0.heavy-hold-in-call: the gate may hold a heavy command up to its cap;
	// the CLI's own timeout for the hook is longer.
	h := cli.Msg{"PreToolUse": []cli.Msg{{"matcher": "Bash", "hookCallbackIds": []string{"gate"}, "timeout": GateHookTimeout}},
		// V0.subagent-admission: a subagent's end hands what waited for it to the thread's agent.
		"SubagentStop": []cli.Msg{{"hookCallbackIds": []string{"substop"}}}}
	if feed {
		h["Stop"] = []cli.Msg{{"hookCallbackIds": []string{"view"}}}
		h["PostToolUse"] = []cli.Msg{{"hookCallbackIds": []string{"viewnudge"}}}
		h["SessionStart"] = []cli.Msg{{"matcher": "compact", "hookCallbackIds": []string{"compact"}}}
	}
	return h
}

// compactHook answers the SessionStart hook after a compaction (SPEC V0.96
// (5)): one line per open change, so the agent keeps the changes' ids.
func (m *Manager) compactHook(s *session) cli.Msg {
	t, ok := m.host.Thread(s.thread)
	if !ok {
		return nil
	}
	lines := core.OpenChangesText(&t)
	if lines == "" {
		return nil
	}
	return cli.Msg{"hookSpecificOutput": cli.Msg{"hookEventName": "SessionStart", "additionalContext": lines}}
}

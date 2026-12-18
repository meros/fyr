package agent

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
)

// SPEC 0.5 V0.143: the watchdog. Fyr writes a message or a control request
// and the CLI acknowledges it (command_lifecycle, control_response). When
// it does not, the process is unresponsive: the thread says since when and
// why, the owner can restart it, and Fyr restarts it itself after
// RestartAfter. A restart ends the process with its background tasks,
// resumes the same session in a new one and delivers the unread messages
// again.

// write sends a user message and arms its acknowledgement check.
func (m *Manager) write(s *session, id string, content []cli.Msg) error {
	now := time.Now()
	m.mu.Lock()
	s.sentAt[id] = now
	if s.lifecycle { // an older CLI reports no delivery
		sent := now
		var check func()
		check = func() {
			m.mu.Lock()
			waiting := !s.closed && s.out[id] == "sent" && s.restarting == ""
			m.mu.Unlock()
			if !waiting {
				return
			}
			// V0.freeze-all: a frozen CLI is not a deaf one, however long
			// the owner's freeze holds.
			if m.holding() {
				m.afterSession(s, m.cfg.AckTimeout, check)
				return
			}
			// V0.153: on a thrashing host a slow CLI is not a deaf one.
			if ok, _ := m.pressured(); ok && time.Since(sent) < m.cfg.AckTimeout+m.cfg.PressureMaxWait {
				m.afterSession(s, m.cfg.AckTimeout, check)
				return
			}
			m.markUnresponsive(s, fmt.Sprintf("it did not take a message within %s", short(time.Since(sent).Round(time.Second))))
		}
		m.afterSessionLocked(s, m.cfg.AckTimeout, check)
	}
	m.mu.Unlock()
	return s.c.SendUser(content, id)
}

// heard notes output from the process. It clears the unresponsive state
// unless the input is closed or a message still waits past its ack time.
func (m *Manager) heard(s *session) {
	now := time.Now()
	m.mu.Lock()
	s.lastOut = now
	clear := s.unresponsive && !s.inputClosed && s.restarting == ""
	for id, st := range s.out {
		if st == "sent" && now.Sub(s.sentAt[id]) >= m.cfg.AckTimeout {
			clear = false
		}
	}
	if clear {
		s.unresponsive = false
		m.stopSessionTimerLocked(s, s.restartAt)
		s.restartAt = nil
	}
	m.mu.Unlock()
	if clear {
		m.observe(s.thread, core.KindResponsive, nil)
	}
}

// markUnresponsive reports the process unresponsive once and arms the
// automatic restart.
func (m *Manager) markUnresponsive(s *session, why string) {
	m.mu.Lock()
	if s.closed || s.unresponsive || s.restarting != "" || m.sessions[s.thread] != s {
		m.mu.Unlock()
		return
	}
	s.unresponsive = true
	since := s.lastOut
	after := m.cfg.RestartAfter
	var auto func()
	auto = func() {
		m.mu.Lock()
		still := !s.closed && s.unresponsive && m.sessions[s.thread] == s && s.restarting == ""
		m.mu.Unlock()
		if still {
			// V0.153: no restart into the same thrash; wait for the host.
			if ok, why := m.pressured(); ok {
				log.Printf("thread %s: restart held: the host is under %s", s.thread, why)
				m.mu.Lock()
				if !s.closed && s.unresponsive && m.sessions[s.thread] == s && s.restarting == "" {
					m.stopSessionTimerLocked(s, s.restartAt)
					s.restartAt = m.afterSessionLocked(s, after, auto)
				}
				m.mu.Unlock()
				return
			}
			if err := m.restart(s.thread, "automatically, after "+short(after)+" without a response"); err != nil {
				log.Printf("thread %s: restart: %v", s.thread, err)
			}
		}
	}
	m.stopSessionTimerLocked(s, s.restartAt)
	s.restartAt = m.afterSessionLocked(s, after, auto)
	m.mu.Unlock()
	if t, ok := m.host.Thread(s.thread); ok {
		if ts := runningTasks(t); len(ts) > 0 {
			why += "; a background task holds the process: " + strings.Join(ts, ", ")
		}
	}
	log.Printf("thread %s: agent not responding: %s", s.thread, why)
	m.observe(s.thread, core.KindUnresponsive, core.UnresponsiveArgs{Since: since, Reason: why})
}

// restart ends the thread's process and resumes its session in a new one,
// delivering the unread messages again.
func (m *Manager) restart(threadID, why string) error {
	m.mu.Lock()
	s := m.sessions[threadID]
	if s == nil {
		// The process is gone already (a fact left from it): start the
		// session again with what waits.
		m.mu.Unlock()
		m.observe(threadID, core.KindRestarted, core.RestartedArgs{Why: why})
		return m.redeliver(threadID, why, nil)
	}
	if s.restarting != "" {
		m.mu.Unlock()
		return fmt.Errorf("the agent is restarting")
	}
	s.restarting = why
	m.stopSessionTimerLocked(s, s.restartAt)
	s.restartAt = nil
	delete(m.sessions, threadID)
	m.mu.Unlock()
	var tasks []string
	if t, ok := m.host.Thread(threadID); ok {
		tasks = runningTasks(t)
	}
	log.Printf("thread %s: restarting the agent: %s", threadID, why)
	s.c.Kill()
	select {
	case <-s.gone:
	case <-time.After(15 * time.Second):
		return fmt.Errorf("the agent process did not end")
	}
	m.observe(threadID, core.KindRestarted, core.RestartedArgs{Why: why, Tasks: tasks})
	return m.redeliver(threadID, why, tasks)
}

// redeliver starts the thread's session again and writes its unread
// messages, the first with Fyr's note of what happened. The conversation
// already shows them; only their delivery state moves.
func (m *Manager) redeliver(threadID, why string, tasks []string) error {
	t, ok := m.host.Thread(threadID)
	if !ok {
		return fmt.Errorf("no thread %s", threadID)
	}
	// A message still pending is in its own deliver, which writes it to the
	// new process (V0.first-message-restart).
	pending := slices.DeleteFunc(append([]core.OutMsg(nil), t.Outbox...), func(o core.OutMsg) bool { return o.Pending })
	s, err := m.ensure(threadID)
	if err != nil {
		if errors.Is(err, errStartInterrupted) {
			for _, o := range pending {
				m.observe(threadID, core.KindMessageState, core.MessageStateArgs{ID: o.ID, State: "cancelled"})
			}
			var ie *startInterruptedError
			if errors.As(err, &ie) && ie.once != nil {
				ie.once.Do(func() { m.observeStartInterrupted(threadID, t.Cwd) })
			} else {
				m.observeStartInterrupted(threadID, t.Cwd)
			}
			return nil
		}
		for _, o := range pending {
			m.observe(threadID, core.KindMessageState, core.MessageStateArgs{ID: o.ID, State: "lost"})
		}
		return err
	}
	fresh := false
	if after, ok := m.host.Thread(threadID); ok && t.SessionID != "" && after.SessionID != t.SessionID {
		fresh = true
	}
	note := "[Fyr] Your previous process could not read messages (its input was closed). This process resumes the same session; the messages below waited for you."
	if fresh {
		note = "[Fyr] Your previous process could not read messages (its input was closed). The messages below waited for you."
	}
	if why != "" {
		note = "[Fyr] Fyr restarted your process (" + why + ") because it stopped taking messages. This process resumes the same session."
		if fresh {
			note = "[Fyr] Fyr restarted your process (" + why + ") because it stopped taking messages."
		}
	}
	if len(tasks) > 0 {
		note += " Its background tasks ended with it: " + strings.Join(tasks, ", ") + ". Start again only what you still need, detached with a bounded lifetime."
	}
	if len(pending) == 0 {
		pending = []core.OutMsg{{ID: newUUID()}}
	}
	for i, o := range pending {
		text := o.Text
		if i == 0 {
			text = strings.TrimSuffix(note+"\n\n"+text, "\n\n")
		} else if text == "" {
			m.observe(threadID, core.KindMessageState, core.MessageStateArgs{ID: o.ID, State: "lost"})
			continue
		}
		if err := m.writeRedelivered(s, threadID, o, text); err != nil {
			return err
		}
	}
	return nil
}

// writeRedelivered writes one redelivered message under s.sendMu, taking any
// pending AtTurn notices on the turn's first message (V0.session-gone-test-flake:
// e.g. the session.gone notice enqueued when ensure started a fresh session).
func (m *Manager) writeRedelivered(s *session, threadID string, o core.OutMsg, text string) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	m.mu.Lock()
	first := !s.live
	s.live = true
	s.everLive = true
	m.stopSessionTimerLocked(s, s.idle)
	s.idle = nil
	s.out[o.ID] = "sent"
	m.mu.Unlock()
	if first {
		if ns := m.take(s, threadID, core.AtTurn); len(ns) > 0 {
			nt := core.NoticeText(ns)
			text = strings.TrimSuffix(nt+"\n\n"+text, "\n\n")
		}
	}
	var evs []core.Event
	if first {
		evs = []core.Event{{Type: "run.started", Data: map[string]any{}}}
	}
	m.observe(threadID, core.KindMessageSent, core.MessageSentArgs{ID: o.ID, First: first, Log: evs, Text: o.Text})
	if err := m.write(s, o.ID, []cli.Msg{{"type": "text", "text": text}}); err != nil {
		m.mu.Lock()
		delete(s.out, o.ID)
		delete(s.sentAt, o.ID)
		if first && len(s.out) == 0 {
			s.live = false
		}
		m.mu.Unlock()
		return err
	}
	return nil
}

// runningTasks names the thread's running background tasks.
func runningTasks(t core.Thread) []string {
	var out []string
	for _, k := range t.Tasks {
		if k.Status == core.TaskRunning {
			d := k.Description
			if d == "" {
				d = k.ID
			}
			out = append(out, d)
		}
	}
	return out
}

// short writes a duration as "60 s" or "10 min".
func short(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	if d >= time.Second {
		return fmt.Sprintf("%d s", int(d.Round(time.Second)/time.Second))
	}
	return d.String()
}

// watchSilence is V0.silent-turn-watchdog: the CLI took a message (so the
// ack check passed) and then said nothing for good. While the turn is live
// with no open top-level tool, background task, ask or approval judge, a
// silence of SilentAfter marks the process unresponsive, which restarts it
// after RestartAfter. It re-arms itself until the session is replaced.
//
// V0.silent-watchdog-pressure: on a thrashing host (V0.153) a slow CLI is
// not a deaf one, so the mark waits up to SilentPressureWait more, looking
// again often, not a whole SilentAfter later. Past that the turn is marked
// anyway, below the thread-run-silent-stuck invariant's 15 min; the
// restart the mark arms is still held while the host thrashes.
func (m *Manager) watchSilence(s *session) {
	var check func()
	check = func() {
		m.mu.Lock()
		if s.closed || m.sessions[s.thread] != s || s.restarting != "" {
			m.mu.Unlock()
			return
		}
		// V0.agy-steer-reply-stored: a turn whose last output is the agent's
		// answer waits on something Fyr cannot see; it is not deaf.
		quiet := s.live && !s.answered && s.openTools == 0 && len(s.judging) == 0 && len(s.asks) == 0 && s.bg == 0 && !s.unresponsive
		silent := time.Since(s.lastOut)
		after, wait := m.cfg.SilentAfter, m.cfg.SilentPressureWait
		m.mu.Unlock()
		next := after
		switch {
		case !quiet:
		case silent < after:
			next = after - silent
		default:
			ok, why := m.pressured()
			if !ok {
				m.markUnresponsive(s, fmt.Sprintf("it said nothing for %s in a running turn", short(silent.Round(time.Second))))
			} else if silent >= after+wait {
				m.markUnresponsive(s, fmt.Sprintf("it said nothing for %s in a running turn, under %s", short(silent.Round(time.Second)), why))
			} else {
				next = min(after+wait-silent, max(after/10, m.poll()))
			}
		}
		m.afterSession(s, next, check)
	}
	m.afterSession(s, m.cfg.SilentAfter, check)
}

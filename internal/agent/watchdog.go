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

// the watchdog. Fyr writes a message or a control request
// and the CLI acknowledges it (command_lifecycle, control_response). When
// it does not, the process is unresponsive: the thread says since when and
// why, the owner can restart it, and Fyr restarts it itself after
// RestartAfter. A restart ends the process with its background tasks,
// resumes the same session in a new one and delivers the unread messages
// again.
//
// A CLI that waits on work Fyr's memory guard holds frozen is not deaf
// either: Fyr makes it wait, and a restart neither thaws that work nor
// reliably ends it (it runs in the thread's job group, outside the CLI's
// process group). While the thread's Frozen record stands the watchdogs do
// not count and the automatic restart holds; the row shows "Frozen by Fyr"
// instead of "not responding".

// guardFrozen says whether Fyr's memory guard holds some of the thread's
// work frozen now, and why. Not under m.mu.
func (m *Manager) guardFrozen(thread string) (bool, string) {
	t, ok := m.host.Thread(thread)
	if !ok || t.Frozen == nil {
		return false, ""
	}
	return true, t.Frozen.Why
}

// guardThawed is guardFrozen, and when the last freeze ended (zero for never).
// Both come from one read of the thread, so a thaw between two looks is
// always seen: a look finds the freeze or its end (V0.ack-from-thaw).
func (m *Manager) guardThawed(thread string) (frozen bool, at time.Time) {
	t, ok := m.host.Thread(thread)
	if ok && t.ThawedAt != nil {
		at = *t.ThawedAt
	}
	return ok && t.Frozen != nil, at
}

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
			// a frozen CLI is not a deaf one, however long
			// the owner's freeze holds.
			if m.holding() {
				m.afterSession(s, m.cfg.AckTimeout, check)
				return
			}
			// nor is one that waits on the job the guard froze; it gets
			// a whole AckTimeout again once the job is thawed.
			frozen, thawed := m.guardThawed(s.thread)
			if frozen {
				m.afterSession(s, min(m.cfg.AckTimeout/4, m.poll()), check)
				return
			}
			if left := m.cfg.AckTimeout - time.Since(later(sent, thawed)); left > 0 {
				m.afterSession(s, left, check)
				return
			}
			// on a thrashing host a slow CLI is not a deaf one.
			if ok, _ := m.pressured(); ok && time.Since(sent) < m.cfg.AckTimeout+m.cfg.PressureMaxWait {
				m.afterSession(s, m.cfg.AckTimeout, check)
				return
			}
			unread := func() bool { return s.out[id] == "sent" }
			m.markUnresponsiveIf(s, unread, fmt.Sprintf("it did not take a message within %s", short(time.Since(sent).Round(time.Second))))
		}
		m.afterSessionLocked(s, m.cfg.AckTimeout, check)
	}
	m.mu.Unlock()
	return s.c.SendUser(content, id)
}

// heard notes output from the process. It clears the unresponsive state
// unless the input is closed or a message still waits past its ack time.
func (m *Manager) heard(s *session) {
	s.told.Lock()
	defer s.told.Unlock()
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
	m.markUnresponsiveIf(s, func() bool { return true }, why)
}

// markUnresponsiveIf is markUnresponsive for a check that decided some time
// ago: still, called under m.mu, says whether what it saw holds. Output that
// came since would otherwise be followed by a mark that nothing clears
// (V0.late-silence-mark).
func (m *Manager) markUnresponsiveIf(s *session, still func() bool, why string) {
	s.told.Lock()
	defer s.told.Unlock()
	m.mu.Lock()
	if s.closed || s.unresponsive || s.restarting != "" || m.sessions[s.thread] != s || !still() {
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
			// no restart into the same thrash, nor out from under the
			// guard's freeze; wait for the host.
			held, why := m.pressured()
			if held {
				why = "the host is under " + why
			} else if ok, fw := m.guardFrozen(s.thread); ok {
				held, why = true, "Fyr's memory guard holds its work frozen ("+fw+")"
			}
			if held {
				log.Printf("thread %s: restart held: %s", s.thread, why)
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
	defer m.handOver()()
	m.mu.Lock()
	s := m.sessions[threadID]
	if s == nil {
		// The process is gone already (a fact left from it): start the
		// session again with what waits.
		m.mu.Unlock()
		m.observe(threadID, core.KindRestarted, core.RestartedArgs{Why: why})
		return m.redeliver(threadID, why, nil, "")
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
	frozen := ""
	if t, ok := m.host.Thread(threadID); ok {
		tasks = runningTasks(t)
		if t.Frozen != nil {
			frozen = t.Frozen.Why
			if frozen == "" {
				frozen = "memory is short"
			}
		}
	}
	log.Printf("thread %s: restarting the agent: %s", threadID, why)
	s.c.Kill()
	select {
	case <-s.gone:
	case <-time.After(15 * time.Second):
		return fmt.Errorf("the agent process did not end")
	}
	m.observe(threadID, core.KindRestarted, core.RestartedArgs{Why: why, Tasks: tasks})
	return m.redeliver(threadID, why, tasks, frozen)
}

// redeliver starts the thread's session again and writes its unread
// messages, the first with Fyr's note of what happened. The conversation
// already shows them; only their delivery state moves. frozen is why the
// guard held some of the thread's work frozen at the restart, "" for none.
func (m *Manager) redeliver(threadID, why string, tasks []string, frozen string) error {
	t, ok := m.host.Thread(threadID)
	if !ok {
		return fmt.Errorf("no thread %s", threadID)
	}
	// A message still pending is in its own deliver, which writes it to the
	// new process.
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
		if m.ending() {
			m.leavePending(threadID, pending)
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
	note += tasksNote(tasks, frozen)
	if len(pending) == 0 {
		pending = []core.OutMsg{{ID: newUUID()}}
	}
	for i, o := range pending {
		m.mu.Lock()
		stopping := m.stopping
		m.mu.Unlock()
		if stopping {
			m.leavePending(threadID, pending[i:])
			return nil
		}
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

// leavePending gives messages that no living process has to the next fyrd,
// which delivers a pending message (V0.start-survives-update). Their text is
// what Fyr wrote to the process that is gone, so it names its sender already.
func (m *Manager) leavePending(threadID string, msgs []core.OutMsg) {
	for _, o := range msgs {
		if o.Text == "" && len(o.Attachments) == 0 {
			continue // Fyr's own note, or a message without its words
		}
		m.observe(threadID, core.KindMessageSent, core.MessageSentArgs{ID: o.ID, Pending: true, Text: o.Text, Attachments: o.Attachments})
	}
}

// writeRedelivered writes one redelivered message under s.sendMu, taking any
// pending AtTurn notices on the turn's first message (e.g. the session.gone notice enqueued when ensure started a fresh session).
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

// tasksNote is what the restart note says of the old process's work. The
// kill takes the CLI's process group; work the memory guard froze lives in
// the thread's job group and may survive it, frozen.
func tasksNote(tasks []string, frozen string) string {
	switch {
	case frozen != "":
		n := " Fyr's memory guard holds some of your work frozen (" + frozen + "), outside the process: it may not have ended with it"
		if len(tasks) > 0 {
			n += ", nor may your background tasks: " + strings.Join(tasks, ", ")
		}
		return n + ". Check what still runs before you start any of it again."
	case len(tasks) > 0:
		return " Its background tasks ended with it: " + strings.Join(tasks, ", ") + ". Start again only what you still need, detached with a bounded lifetime."
	}
	return ""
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

// later is the later of two times.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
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

// watchSilence detects a silent turn: the CLI took a message (so the
// ack check passed) and then said nothing for good. While the turn is live
// with no open top-level tool, background task, ask or approval judge, a
// silence of SilentAfter marks the process unresponsive, which restarts it
// after RestartAfter. It re-arms itself until the session is replaced.
//
// on a thrashing host a slow CLI is
// not a deaf one, so the mark waits up to SilentPressureWait more, looking
// again often, not a whole SilentAfter later. Past that the turn is marked
// anyway, below the thread-run-silent-stuck invariant's 15 min; the
// restart the mark arms is still held while the host thrashes.
func (m *Manager) watchSilence(s *session) {
	var check func()
	check = func() {
		if next, again := m.checkSilence(s); again {
			m.afterSession(s, next, check)
		}
	}
	m.afterSession(s, m.cfg.SilentAfter, check)
}

// checkSilence is one look of the silence watchdog: it marks a deaf turn, and
// says when to look again, or that the session is over.
func (m *Manager) checkSilence(s *session) (next time.Duration, again bool) {
	m.mu.Lock()
	if s.closed || m.sessions[s.thread] != s || s.restarting != "" {
		m.mu.Unlock()
		return 0, false
	}
	// a turn whose last output is the agent's
	// answer waits on something Fyr cannot see; it is not deaf.
	quiet := s.live && !s.answered && s.openTools == 0 && len(s.judging) == 0 && len(s.asks) == 0 && s.bg == 0 && !s.unresponsive
	heard := s.lastOut
	after, wait := m.cfg.SilentAfter, m.cfg.SilentPressureWait
	m.mu.Unlock()
	if !quiet {
		return after, true
	}
	frozen, thawed := m.guardThawed(s.thread)
	if frozen {
		// the guard froze its work: not deaf; look again later.
		return after, true
	}
	silent := time.Since(later(heard, thawed)) // it could say nothing while frozen
	if silent < after {
		return after - silent, true
	}
	ok, why := m.pressured()
	if ok && silent < after+wait {
		return min(after+wait-silent, max(after/10, m.poll())), true
	}
	reason := fmt.Sprintf("it said nothing for %s in a running turn", short(time.Since(heard).Round(time.Second)))
	if ok {
		reason += ", under " + why
	}
	m.markUnresponsiveIf(s, func() bool { return s.lastOut.Equal(heard) }, reason)
	return after, true
}

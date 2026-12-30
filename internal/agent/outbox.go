package agent

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/gitwt"
	"github.com/meros/fyr/internal/usage"
)

// The outbox: a message to the agent, its attachments, and
// its delivery state until the CLI reads it.

// inlineImage is the set of image types Claude takes as image blocks.
var inlineImage = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// withAttachments adds image blocks for small images and lists every
// attachment with its path in the text.
func (m *Manager) withAttachments(e core.SendFx) (core.SendFx, []map[string]any) {
	var metas []map[string]any
	if len(e.Attachments) == 0 || m.cfg.Attachments == nil {
		return e, nil
	}
	var lines []string
	for _, id := range e.Attachments {
		a, err := m.cfg.Attachments(id)
		if err != nil {
			continue
		}
		metas = append(metas, map[string]any{"id": a.ID, "name": a.Name, "mediaType": a.MediaType, "size": a.Size})
		if inlineImage[a.MediaType] && a.Size <= 5<<20 {
			if b, err := os.ReadFile(a.Path); err == nil {
				e.Images = append(e.Images, core.Image{MediaType: a.MediaType, Data: base64.StdEncoding.EncodeToString(b)})
			}
		}
		if strings.Contains(e.Text, a.Path) {
			continue // a message left by leavePending carries its lines
		}
		lines = append(lines, fmt.Sprintf("Attached: %s (%s, %s) at %s", a.Name, a.MediaType, humanSize(a.Size), a.Path))
	}
	if len(lines) > 0 {
		if e.Text != "" {
			e.Text += "\n\n"
		}
		e.Text += strings.Join(lines, "\n")
	}
	return e, metas
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d kB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

func content(e core.SendFx) []cli.Msg {
	var out []cli.Msg
	for _, im := range e.Images {
		out = append(out, cli.Msg{"type": "image", "source": cli.Msg{"type": "base64", "media_type": im.MediaType, "data": im.Data}})
	}
	if e.Text != "" {
		out = append(out, cli.Msg{"type": "text", "text": e.Text})
	}
	return out
}

// send writes a user message; a non-nil result gets the result of the turn
// that reads it.
func (m *Manager) send(threadID string, e core.SendFx, result chan cli.TurnEnded) error {
	return m.sendAs(threadID, e, result, triggerOf(e))
}

// sendAs is send with what the message starts when it starts a turn.
func (m *Manager) sendAs(threadID string, e core.SendFx, result chan cli.TurnEnded, trig string) error {
	if e.MessageID == "" {
		e.MessageID = newUUID()
	}
	userText := e.Text
	e, metas := m.withAttachments(e)
	// the owner's message is in the conversation
	// (Sent) before the process starts, so a start that waits for the
	// machine (up to PressureMaxWait) shows it with the wait line.
	ud := map[string]any{"id": e.MessageID, "text": userText, "images": len(e.Images)}
	if metas != nil {
		ud["attachments"] = metas
	}
	if e.From != "" {
		ud["from"] = e.From
	}
	// pending until deliver hands it to a process,
	// with the sender's words, so a Fyr restart in between delivers it again.
	m.observe(threadID, core.KindMessageSent, core.MessageSentArgs{ID: e.MessageID, Attachments: e.Attachments, Log: []core.Event{{Type: "user", Data: ud}},
		Pending: true, Text: userText, From: e.From})
	if e.From == "" && isLoop(userText) {
		m.noteLoop(threadID) // /loop keeps the CLI's timers
	}
	// while the owner's freeze holds, the message waits in
	// the conversation and goes to the agent at the thaw.
	if m.holdSend(threadID, heldSend{e: e, result: result, trig: trig}) {
		return nil
	}
	return m.deliver(threadID, e, result, trig)
}

// resend delivers a message the conversation already shows: one the last
// Fyr recorded but never handed to a process.
func (m *Manager) resend(threadID string, e core.SendFx) error {
	e, _ = m.withAttachments(e)
	trig := triggerOf(e)
	if m.holdSend(threadID, heldSend{e: e, trig: trig}) {
		return nil
	}
	return m.deliver(threadID, e, nil, trig)
}

// observeStartInterrupted ends a thread's start cleanly as an owner Stop, never as a failure.
func (m *Manager) observeStartInterrupted(threadID, cwd string) {
	if cwd == "" {
		if t, ok := m.host.Thread(threadID); ok {
			cwd = t.Cwd
		}
	}
	var git core.GitFacts
	if cwd != "" {
		git = gitwt.Facts(cwd)
	}
	m.observe(threadID, core.KindRunEnded, core.RunEndedArgs{Git: git, Data: map[string]any{"interrupted": true}})
}

// ensureOpen is ensure for a delivery: it returns the session with sendMu
// and m.mu held. A process whose input was closed can exit between ensure and
// the locks. Its exit has then already handed over the messages it held back, so
// one held on it now would wait for good: the next process takes it instead.
func (m *Manager) ensureOpen(threadID string) (*session, error) {
	for {
		s, err := m.ensure(threadID)
		if err != nil {
			return nil, err
		}
		s.sendMu.Lock()
		m.mu.Lock()
		if !s.closed || !s.inputClosed || m.stopping {
			return s, nil
		}
		m.mu.Unlock()
		s.sendMu.Unlock()
	}
}

// leaveToNext ends a delivery that fyrd's own stop cut before anything was
// written. The message stays pending, and the next fyrd delivers it
// (V0.first-message-restart, V0.start-survives-update). Only a message whose
// sender waits for its result is withdrawn: that sender dies with this fyrd.
func (m *Manager) leaveToNext(threadID, id string, result chan cli.TurnEnded, cause error) error {
	if result != nil {
		m.observe(threadID, core.KindMessageState, core.MessageStateArgs{ID: id, State: "cancelled"})
		return cause
	}
	log.Printf("thread %s: fyrd stops; the next one delivers message %s (%v)", threadID, id, cause)
	return nil
}

// deliver starts the thread's process if needed and writes the message
// sendAs recorded.
func (m *Manager) deliver(threadID string, e core.SendFx, result chan cli.TurnEnded, trig string) error {
	defer m.handOver()()
	s, err := m.ensureOpen(threadID)
	if err != nil {
		if errors.Is(err, errStartInterrupted) {
			// owner pressed Stop while the session was
			// still starting. Withdraw the pending message and end cleanly as an
			// owner Stop (not a failure).
			m.observe(threadID, core.KindMessageState, core.MessageStateArgs{ID: e.MessageID, State: "cancelled"})
			var ie *startInterruptedError
			if errors.As(err, &ie) && ie.once != nil {
				ie.once.Do(func() { m.observeStartInterrupted(threadID, "") })
			} else {
				m.observeStartInterrupted(threadID, "")
			}
			if result != nil {
				return err
			}
			return nil
		}
		if m.ending() {
			return m.leaveToNext(threadID, e.MessageID, result, err)
		}
		// the message stays in the log, marked lost.
		m.observe(threadID, core.KindSendFailed, core.SendFailedArgs{Message: "Could not start the agent: " + err.Error(),
			Log: []core.Event{{Type: "message.state", Data: map[string]any{"id": e.MessageID, "state": "lost"}}, {Type: "run.ended", Data: map[string]any{"failure": map[string]any{"class": "process", "message": err.Error()}}}}})
		return err
	}
	defer s.sendMu.Unlock()
	first := !s.live
	if first && s.interrupt {
		// Stop arrived right after ensureAs installed
		// the fresh session and before deliver started the turn.
		s.interrupt = false
		m.mu.Unlock()
		m.observe(threadID, core.KindMessageState, core.MessageStateArgs{ID: e.MessageID, State: "cancelled"})
		m.observeStartInterrupted(threadID, s.cwd)
		m.armIdle(s)
		if result != nil {
			return errStartInterrupted
		}
		return nil
	}
	if m.stopping {
		// StopAll lets go of this process: nothing is written to it now.
		m.mu.Unlock()
		return m.leaveToNext(threadID, e.MessageID, result, errors.New("agent manager is stopping"))
	}
	s.live = true
	s.everLive = true
	noteTrigger(s, e.MessageID, trig, first)
	if s.idle != nil {
		s.idle.Stop()
	}
	s.out[e.MessageID] = "sent"
	// a closed input reads nothing; the message waits for the
	// next process.
	hold := s.inputClosed
	if hold {
		s.held[e.MessageID] = true
	}
	holdFor := hold && s.bg > 0
	if result != nil {
		// Under the same lock as out, so no result can see the waiter
		// before it sees the message as unread.
		s.results = append(s.results, waiter{e.MessageID, result})
	}
	m.mu.Unlock()
	if e.From == core.FromHandover {
		// Fyr's own words, no prefix.
	} else if e.From == core.FromView {
		// a press in the live view; the user pressed it.
		e.Text = "[From the live view] " + e.Text
	} else if e.From != "" {
		// tell the receiving agent which thread wrote this.
		label := e.From
		if ft, ok := m.host.Thread(e.From); ok && ft.Title != "" {
			label = fmt.Sprintf("%q (%s)", ft.Title, e.From)
		}
		e.Text = "[From thread " + label + "] " + e.Text
	}
	// the CLI runs a command or a skill only when the
	// message's text starts with "/", so a notice in front of it turned
	// the owner's /command into plain text. Its notices stay pending: the
	// run's hooks take them, or the feed after the run.
	command := e.From == "" && strings.HasPrefix(strings.TrimSpace(e.Text), "/")
	noticeBytes := 0
	if first && !command {
		// the turn this message starts carries the pending
		// notices, before its words; they are taken, so no tool call
		// repeats them.
		if ns := m.take(s, threadID, core.AtTurn); len(ns) > 0 {
			nt := core.NoticeText(ns)
			e.Text = strings.TrimSuffix(nt+"\n\n"+e.Text, "\n\n")
			noticeBytes = len(nt)
		}
	}
	// Fyr's words in the message (its notices, a notice
	// turn, a handover's ask) are Fyr's in the context.
	if trig == usage.TriggerNotice || trig == usage.TriggerWake || trig == usage.TriggerHandover {
		noticeBytes = len(e.Text)
	}
	m.ovInject(s, len(e.Text), noticeBytes)
	var evs []core.Event
	if first {
		evs = append(evs, core.Event{Type: "run.started", Data: map[string]any{}})
	}
	m.observe(threadID, core.KindMessageSent, core.MessageSentArgs{ID: e.MessageID, First: first, Log: evs, Text: e.Text, Attachments: e.Attachments})
	if hold {
		if holdFor {
			m.markUnresponsive(s, "its input is closed, so it reads no message; it lives on only for its background work")
		}
		return nil
	}
	// the owner's message during a long
	// foreground command moves it to the background. Only the owner's own
	// words (not a notice, a view press or another thread), and not a
	// /command, whose text must start with "/". The line goes only to the
	// agent: the outbox keeps the owner's text (above) for a resend.
	var move func()
	if e.From == "" && !first && !command {
		// the owner's message ends a held heavy
		// command's wait, so the agent reads it at once.
		m.endHolds(s, holdOwnerMessage)
		var line string
		if line, move = m.toBackground(s); line != "" {
			e.Text = line + "\n\n" + e.Text
		}
	}
	if first {
		// if Stop arrived in the handoff window between
		// KindMessageSent(First: true) and SendUser, abort before writing so no
		// turn burns on the CLI.
		m.mu.Lock()
		stopped := s.interrupt
		if stopped {
			delete(s.out, e.MessageID)
			delete(s.sentAt, e.MessageID)
			delete(s.trigs, e.MessageID)
			if len(s.out) == 0 {
				s.live = false
				s.interrupt = false
				s.trigger = ""
			}
			if result != nil {
				kept := s.results[:0]
				for _, w := range s.results {
					if w.msg != e.MessageID || w.ch != result {
						kept = append(kept, w)
					}
				}
				s.results = kept
			}
		}
		m.mu.Unlock()
		if stopped {
			m.observe(threadID, core.KindMessageState, core.MessageStateArgs{ID: e.MessageID, State: "cancelled"})
			m.observeStartInterrupted(threadID, s.cwd)
			m.armIdle(s)
			if result != nil {
				return errStartInterrupted
			}
			return nil
		}
	}
	if err := m.write(s, e.MessageID, content(e)); err != nil {
		m.mu.Lock()
		delete(s.out, e.MessageID)
		delete(s.sentAt, e.MessageID)
		delete(s.trigs, e.MessageID)
		if first && len(s.out) == 0 {
			s.live = false
			s.trigger = ""
		}
		if result != nil {
			kept := s.results[:0]
			for _, w := range s.results {
				if w.msg != e.MessageID || w.ch != result {
					kept = append(kept, w)
				}
			}
			s.results = kept
		}
		m.mu.Unlock()
		return err
	}
	if move != nil {
		move()
	}
	return nil
}

// delivered moves a message to a new state and records it once.
// It ignores a message that is no longer unread, and a "cancelled" report
// for a message whose cancel request is still out (cancelMessage records it).
func (m *Manager) delivered(s *session, id, state string) {
	m.mu.Lock()
	cur := s.out[id]
	if cur == "" || cur == state || (state == "cancelled" && s.cancelling[id]) {
		m.mu.Unlock()
		return
	}
	if core.Unread(state) {
		s.out[id] = state
	} else {
		delete(s.out, id)
		delete(s.sentAt, id)
	}
	m.mu.Unlock()
	m.observe(s.thread, core.KindMessageState, core.MessageStateArgs{ID: id, State: state})
}

// unread lists the messages the agent has not read.
func (m *Manager) unread(s *session) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(s.out))
	for id := range s.out {
		ids = append(ids, id)
	}
	return ids
}

// cancelMessage withdraws a message from the CLI's queue.
func (m *Manager) cancelMessage(threadID, id string) error {
	m.mu.Lock()
	s := m.sessions[threadID]
	waiting := s != nil && s.out[id] != ""
	if waiting && s.out[id] == "accepted" {
		// Decision 0048: the agent has it; no CLI can take a prompt back.
		m.mu.Unlock()
		return fmt.Errorf("The agent already has this message and reads it at its next step")
	}
	if waiting {
		s.cancelling[id] = true
	}
	m.mu.Unlock()
	if !waiting {
		return fmt.Errorf("The agent has already read this message")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ok, err := s.c.CancelMessage(ctx, id)
	m.mu.Lock()
	delete(s.cancelling, id)
	m.mu.Unlock()
	if err != nil {
		return fmt.Errorf("The agent cannot withdraw this message: %v", err)
	}
	if !ok {
		return fmt.Errorf("The agent has already read this message")
	}
	m.delivered(s, id, "cancelled")
	return nil
}

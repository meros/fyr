package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/meros/fyr/internal/cli"
	"log"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/approval"
)

// Decisions (SPEC 4): a permission request becomes a Decision on the
// thread; the owner's answer goes back to the CLI.

// permRequest is one permission request of the CLI until it is answered.
// Its context ends when the CLI withdraws it, whatever permission is doing
// then (V0.cancel-wins).
type permRequest struct {
	ctx      context.Context
	withdraw context.CancelFunc
}

const deniedWithdrawn = "The request was cancelled."

// requested notes a permission request on the CLI's reader, so a cancel that
// overtakes the permission call finds it. permission forgets it.
func (m *Manager) requested(s *session, reqID string) {
	m.mu.Lock()
	m.requestLocked(s, reqID)
	m.mu.Unlock()
}

func (m *Manager) requestLocked(s *session, reqID string) *permRequest {
	r := s.reqs[reqID]
	if r == nil {
		r = &permRequest{}
		r.ctx, r.withdraw = context.WithCancel(context.Background())
		s.reqs[reqID] = r
	}
	return r
}

// permission turns a permission request into a Decision and waits for the
// answer (SPEC 5.6, 12.3). AskUserQuestion becomes kind "ask".
func (m *Manager) permission(s *session, req cli.PermissionRequest) cli.PermissionReply {
	tool, input, reqID, agentID := req.Tool, req.Input, req.ID, req.Agent
	m.mu.Lock()
	r := m.requestLocked(s, reqID)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(s.reqs, reqID)
		m.mu.Unlock()
		r.withdraw()
	}()
	// a request the runner asks again after a restart finds the
	// Decision the last fyrd opened.
	d := core.Decision{ID: decisionID(s.proc, reqID), Assignee: core.Owner, Agent: agentID}
	if tool == "AskUserQuestion" {
		d.Kind = core.DecisionAsk
		b, _ := json.Marshal(input["questions"])
		json.Unmarshal(b, &d.Questions)
	} else {
		// Deterministic policy gates always win before the judge or the owner.
		if why := core.Gate(tool, input); why != "" {
			return cli.Deny(why)
		}
		d.Kind, d.Tool, d.Input = core.DecisionApproval, tool, input
	}
	// an adopted process's open question has its channel already
	// (Adopt made it), and maybe the owner's answer in it. Otherwise check
	// before the channel exists: an answer that comes after it closes the
	// Decision, and the check must not open it again.
	m.mu.Lock()
	if s.closed {
		m.mu.Unlock()
		return cli.Deny("The agent process ended.")
	}
	ch, pre := s.asks[d.ID]
	delete(s.adopted, d.ID)
	if r.ctx.Err() != nil {
		delete(s.asks, d.ID) // an adopted question: cancelRequest closed its card
		m.mu.Unlock()
		return cli.Deny(deniedWithdrawn)
	}
	m.mu.Unlock()
	known := pre || m.hasDecision(s.thread, d.ID)

	// on projects with toolApproval="auto", judge new
	// tool approval requests before waking the owner.
	if d.Kind == core.DecisionApproval && !known && m.cfg.ApprovalContext != nil {
		if ac := m.cfg.ApprovalContext(s.thread); ac.AutoJudge {
			jctx, jcancel := context.WithCancel(r.ctx)
			m.mu.Lock()
			if s.closed || m.sessions[s.thread] != s {
				m.mu.Unlock()
				jcancel()
				return cli.Deny("The agent process ended.")
			}
			if s.judging == nil {
				s.judging = map[string]context.CancelFunc{}
			}
			s.judging[reqID] = jcancel
			m.mu.Unlock()

			allow, reason, model, dur, cached := m.judgeApproval(jctx, s, tool, input, agentID, ac)
			cancelled := jctx.Err() != nil

			m.mu.Lock()
			delete(s.judging, reqID)
			m.mu.Unlock()
			jcancel()

			if cancelled {
				return cli.Deny("The approval request was cancelled.")
			}
			if allow {
				data := map[string]any{
					"tool":       tool,
					"summary":    approval.ToolSummary(tool, input),
					"reason":     reason,
					"durationMs": dur.Milliseconds(),
				}
				if model != "" {
					data["model"] = model
				}
				if cached {
					data["cached"] = true
				}
				m.observe(s.thread, core.KindRecord, []core.Event{{Type: core.EventDecisionAutoApproved, Data: data}})
				return cli.Allow(input)
			}
			d.JudgeNote = reason
			d.Shape = core.ApprovalShape(input, ac.ShapeRoots()...) // the owner's answer counts
		}
	}

	m.mu.Lock()
	if s.closed || (!pre && m.sessions[s.thread] != s) || (pre && s.asks[d.ID] != ch) {
		m.mu.Unlock()
		return cli.Deny("The agent process ended.")
	}
	if r.ctx.Err() != nil {
		delete(s.asks, d.ID)
		m.mu.Unlock()
		return cli.Deny(deniedWithdrawn)
	}
	if ch == nil {
		ch = make(chan core.Effect, 1)
		s.asks[d.ID] = ch
	}
	m.mu.Unlock()
	if !known {
		m.observe(s.thread, core.KindDecisionOpened, d)
		// A cancel, or the end of the process, may have closed the card
		// before it opened: close it again, now that it is there. One that
		// comes after this look finds the card open.
		m.mu.Lock()
		late := r.ctx.Err() != nil || (s.closed && !s.detached)
		m.mu.Unlock()
		if late {
			m.observe(s.thread, core.KindDecisionGone, d.ID)
		}
	}

	ans, ok := <-ch
	m.mu.Lock()
	delete(s.asks, d.ID)
	m.mu.Unlock()
	if !ok || ans.Kind == core.EffectCancel {
		return cli.Deny("The owner closed the question without answering it.")
	}
	if d.Kind == core.DecisionAsk {
		answers := map[string]any{}
		for k, v := range ans.AsAnswer().Answers {
			answers[k] = v
		}
		for _, q := range ans.AsAnswer().Skipped { // a question the owner left without an answer
			answers[q] = core.SkippedAnswer
		}
		in := copyMap(input)
		in["answers"] = answers
		return cli.Allow(in)
	}
	if ans.Allow {
		return cli.Allow(input)
	}
	return cli.Deny("The user denied this tool call.")
}

func (m *Manager) answer(threadID string, e core.Effect) error {
	// Send under the lock and never block: read() closes the ask channels
	// under the same lock when the process ends, and the channel holds one
	// answer, so a second answer finds it full (review 2026-11-15).
	m.mu.Lock()
	s := m.sessions[threadID]
	var ch chan core.Effect
	if s != nil {
		ch = s.asks[e.AsAnswer().DecisionID]
	}
	sent := false
	if ch != nil {
		select {
		case ch <- e:
			sent = true
		default:
		}
	}
	m.mu.Unlock()
	if ch == nil {
		return fmt.Errorf("the question is no longer open in the agent")
	}
	if !sent {
		return fmt.Errorf("the question was already answered")
	}
	text := ""
	if e.AsAnswer().Answers != nil || len(e.AsAnswer().Skipped) > 0 {
		parts := []string{}
		for q, a := range e.AsAnswer().Answers {
			parts = append(parts, q+" → "+a)
		}
		for _, q := range e.AsAnswer().Skipped {
			parts = append(parts, q+" → "+core.SkippedAnswer)
		}
		text = strings.Join(parts, "\n")
	} else if e.Allow {
		text = "allowed"
	} else {
		text = "denied"
	}
	m.observe(threadID, core.KindRecord, []core.Event{{Type: "decision.closed", Data: map[string]any{"id": e.AsAnswer().DecisionID, "answer": text}}})
	return nil
}

// cancelAsk withdraws a question the owner cancelled from the run that
// waits on it: its tool call hears a deny and goes on. An
// ask asked with Fyr's tool has no process, and its card is already closed.
func (m *Manager) cancelAsk(threadID, id string) error {
	m.mu.Lock()
	s := m.sessions[threadID]
	var ch chan core.Effect
	if s != nil {
		ch = s.asks[id]
	}
	sent := false
	if ch != nil {
		select {
		case ch <- core.Effect{Kind: core.EffectCancel}:
			sent = true
		default:
		}
	}
	m.mu.Unlock()
	if ch == nil {
		return nil // nobody waits in a tool call: the reduce closed the card
	}
	if !sent {
		return fmt.Errorf("the question was already answered")
	}
	return nil
}

// cancelRequest withdraws a permission request for the CLI. It wins wherever
// permission is: not started, at the judge, opening the card or waiting.
func (m *Manager) cancelRequest(s *session, reqID string) {
	m.mu.Lock()
	if r := s.reqs[reqID]; r != nil {
		r.withdraw()
	}
	// The id is made from the request's, so the card of an adopted process
	// is found before the runner asked its request again.
	id := decisionID(s.proc, reqID)
	ch := s.asks[id]
	if ch != nil {
		select {
		case ch <- core.Effect{Kind: core.EffectCancel}:
		default:
		}
	}
	if s.reqs[reqID] == nil && s.adopted[id] {
		// Withdrawn before this fyrd got the request: no permission call
		// comes to take the channel away.
		delete(s.adopted, id)
		delete(s.asks, id)
	}
	m.mu.Unlock()
	if ch == nil {
		return
	}
	m.observe(s.thread, core.KindDecisionGone, id)
}

func (m *Manager) doInterrupt(threadID string) error {
	m.mu.Lock()
	s := m.sessions[threadID]
	sendCLI := false
	if s != nil {
		if s.live || !s.everLive {
			s.interrupt = true
			s.stopAt = time.Now()
			sendCLI = s.live
		}
	} else if st := m.starting[threadID]; st != nil {
		// cancel the in-flight start instead of
		// dropping the owner's Stop while the process launches or initializes.
		st.interrupted = true
		if st.cancel != nil {
			st.cancel()
		}
	}
	m.mu.Unlock()
	if !sendCLI {
		return nil
	}
	m.endHolds(s, holdOwnerStop) // Stop ends a held heavy command's wait
	ctx, cancel := context.WithTimeout(context.Background(), m.cfg.ControlTimeout)
	defer cancel()
	err := s.c.Interrupt(ctx)
	if ok, why := m.pressured(); err != nil && ctx.Err() != nil && ok {
		// slow, not deaf, on a thrashing host.
		log.Printf("thread %s: Stop not answered within %s under %s", threadID, short(m.cfg.ControlTimeout), why)
	} else if err != nil && ctx.Err() != nil {
		// the CLI did not answer the Stop.
		m.markUnresponsive(s, fmt.Sprintf("it did not answer Stop within %s", short(m.cfg.ControlTimeout)))
	}
	return err
}

// hasDecision reports whether a thread has a Decision open with id.
func (m *Manager) hasDecision(thread, id string) bool {
	t, ok := m.host.Thread(thread)
	if !ok {
		return false
	}
	for _, d := range t.Decisions {
		if d.ID == id {
			return true
		}
	}
	return false
}

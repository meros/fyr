package agent

import (
	"fmt"
	"log"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/usage"
)

// V0.usage-ledger (decision 0041): each result's usage goes to the meter
// with the dimensions it has now.

// triggerOf names what a message starts when it starts a turn.
func triggerOf(e core.Effect) string {
	switch e.From {
	case "":
		return usage.TriggerOwner
	case core.FromView:
		return usage.TriggerView
	case core.FromHandover:
		return usage.TriggerHandover
	}
	return usage.TriggerThread
}

// noticeTrigger names what the feed's notices start: a wake when one of
// them is a Rule's (a watch, a wake-up), else a notice.
func noticeTrigger(ns []core.Notice) string {
	for _, n := range ns {
		if strings.HasPrefix(n.About, "rule:") {
			return usage.TriggerWake
		}
	}
	return usage.TriggerNotice
}

// noteTrigger keeps what a message starts: the turn's trigger when it
// starts one now, else the message's, for when the CLI starts it.
func noteTrigger(s *session, id, trig string, first bool) {
	if first {
		s.trigger = trig
		return
	}
	if s.trigs == nil {
		s.trigs = map[string]string{}
	}
	s.trigs[id] = trig
}

// queuedStarted: a queued message starts a turn (command_lifecycle
// started); the turn takes its trigger. Call with m.mu held.
func queuedStarted(s *session, id string) {
	if t := s.trigs[id]; t != "" && !s.live {
		s.trigger = t
	}
	delete(s.trigs, id)
}

// threadUsage reads a result's usage with the reader of the thread's
// adapter, looked up only when a result comes.
type threadUsage struct {
	m *Manager
	s *session
}

func (u threadUsage) Usage(msg cli.Msg) (cli.UsageReport, bool) {
	if r := u.m.usageReader(u.s); r != nil {
		return r.Usage(msg)
	}
	return cli.UsageReport{}, false
}

// usageReader is the usage reader of s's thread's adapter, nil when it has
// none.
func (m *Manager) usageReader(s *session) cli.UsageReader {
	if m.cfg.Meter == nil {
		return nil
	}
	t, ok := m.host.Thread(s.thread)
	if !ok {
		return nil
	}
	ad, err := m.adapter(m.cfg.Profile(t.Profile))
	if err != nil {
		return nil
	}
	ur, _ := ad.(cli.UsageReader)
	return ur
}

// meterResult records a turn's usage. It runs for every result, a stray
// one too: a result outside a turn still used tokens. seq is the runner's
// number of the result's line, 0 without a runner.
func (m *Manager) meterResult(s *session, res cli.TurnEnded, seq int64) {
	if m.cfg.Meter == nil || res.Usage == nil {
		return
	}
	t, ok := m.host.Thread(s.thread)
	if !ok {
		return
	}
	p := m.cfg.Profile(t.Profile)
	ad, err := m.adapter(p)
	if err != nil {
		return
	}
	r := *res.Usage
	m.mu.Lock()
	trig, model := s.trigger, s.model
	m.mu.Unlock()
	if trig == "" {
		trig = usage.TriggerBackground
	}
	if model == "" {
		model = t.Model
	}
	id := r.ID
	if id == "" {
		// A CLI that names no result: the runner's sequence number names the
		// line in this process, so a line delivered again is the same one.
		if seq == 0 {
			id = newUUID()
		} else {
			id = fmt.Sprintf("%s:%d", s.proc, seq)
		}
	}
	if r.Session == "" {
		r.Session = t.SessionID
	}
	effort := t.Effort
	if effort == "" {
		effort = s.effort
	}
	d := usage.Dims{Source: usage.SourceTurn, Trigger: trig, Thread: t.ID, Project: t.ProjectID, Provider: p.ID,
		Adapter: ad.ID(), MainModel: model, Effort: effort}
	if m.cfg.ThreadSource != nil {
		if src := m.cfg.ThreadSource(t.ID); src != "" {
			d.Source = src // V0.usage-jobs: a project's setup run is Fyr's job
		}
	}
	if rows := m.record(id, d, r); len(rows) > 0 {
		// V0.usage-overhead: the turn's overhead, beside the report that counted it.
		m.mu.Lock()
		dis := s.disallowed
		m.mu.Unlock()
		m.ovResult(s, id, usage.MainModel(r, model), cliProfile{p: p, disallowed: dis})
	}
}

// record gives a report its account and writes it; it returns the rows it
// wrote (none for a report seen before).
func (m *Manager) record(id string, d usage.Dims, r cli.UsageReport) []store.UsageRow {
	if m.cfg.Account != nil {
		d.Account, d.Billing = m.cfg.Account(d.Provider)
	}
	rows, err := m.cfg.Meter.Record(id, d, r)
	if err != nil {
		log.Printf("usage: %s %s: %v", d.Source, d.Thread, err)
	}
	return rows
}

// jobResult is the Launch.Result of a system job's print run
// (V0.usage-jobs): it records the call as Fyr's own, for the thread it
// served ("" for none, as a search).
func (m *Manager) jobResult(job, thread string, a SystemAgent, ad cli.Adapter, effort string) func(cli.Msg) {
	ur, ok := ad.(cli.UsageReader)
	if m.cfg.Meter == nil || !ok {
		return nil
	}
	return func(msg cli.Msg) {
		r, ok := ur.Usage(msg)
		if !ok {
			return
		}
		// A print run is one session of one turn, never resumed: no
		// baseline to keep.
		r.Scope = cli.PerTurn
		d := usage.Dims{Source: usage.SourceJob(job), Thread: thread, Provider: a.Profile.ID, Adapter: ad.ID(),
			MainModel: a.Model, Effort: effort}
		if t, ok := m.host.Thread(thread); ok && thread != "" {
			d.Project = t.ProjectID
		}
		id := r.ID
		if id == "" {
			id = newUUID()
		}
		m.record("job:"+id, d, r)
	}
}

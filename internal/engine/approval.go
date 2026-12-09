package engine

import (
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/approval"
)

const approvalContextEvents = 200

// ApprovalContext reads the project, thread metadata, and recent owner-authored
// and parent-thread messages for the tool approval judge (V0.tool-approval-judge,
// V0.approval-judge-context). It releases e.mu before reading the event log (V0.147).
func (e *Engine) ApprovalContext(threadID string) approval.Context {
	e.mu.Lock()
	t := e.threads[threadID]
	if t == nil {
		e.mu.Unlock()
		return approval.Context{}
	}
	var p *core.Project
	if t.ProjectID != "" {
		p = e.projects[t.ProjectID]
	}
	ac := approval.Context{
		AutoJudge:     e.resolveProjectLocked(p).AutoJudgesApprovals(),
		ThreadTitle:   t.Title,
		ThreadBranch:  t.Branch,
		ThreadProfile: t.Profile,
		ThreadModel:   t.Model,
	}
	if p != nil {
		ac.ProjectName = p.Name
		ac.ProjectFolder = p.Folder
	}
	parent := t.Parent
	e.mu.Unlock()

	if !ac.AutoJudge {
		return ac
	}
	evs, err := e.st.EventsFor(threadID, 0, approvalContextEvents, true)
	if err != nil {
		return ac
	}
	turns := readTurns(evs)
	for _, tr := range turns {
		if tr.Kind != turnUser {
			continue
		}
		if tr.From == "" {
			ac.Messages = append(ac.Messages, approval.Message{Text: tr.Text})
		} else if parent != "" && tr.From == "thread:"+parent {
			// V0.approval-judge-context: include follow-up parent messages (not only
			// the initial brief) so later greenlights/instructions reach the judge.
			ac.Messages = append(ac.Messages, approval.Message{Text: tr.Text, FromParent: true})
		}
	}
	return ac
}

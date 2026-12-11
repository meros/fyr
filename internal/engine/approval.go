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
		ThreadFolder:  t.Cwd,
		ThreadBranch:  t.Branch,
		ThreadProfile: t.Profile,
		ThreadModel:   t.Model,
	}
	if p != nil {
		ac.ProjectName = p.Name
		ac.ProjectFolder = p.Folder
		ac.Rules = p.ApprovalRules // V0.approval-rules: the owner's, never an agent's
	}
	if ac.AutoJudge {
		ac.Changes = approvalChanges(t.Changes)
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

// approvalChanges are the thread's code changes as the judge sees them
// (V0.approval-rules): the repo, branch, worktree and PR of each change that
// is not ended, done or dismissed. Newest last; FormatPrompt keeps the last few.
func approvalChanges(cs []core.Change) []approval.Change {
	var out []approval.Change
	for i := range cs {
		c := &cs[i]
		if c.Kind != core.KindCode || c.Phase.Ended() || c.IsDone() || c.Dismissed {
			continue
		}
		ac := approval.Change{Branch: c.Branch}
		if w := c.Workspace; w != nil {
			ac.Repo, ac.Worktree = w.Repo, w.Path
			if ac.Branch == "" {
				ac.Branch = w.Branch
			}
		}
		if pr := c.PR; pr != nil {
			if ac.Repo == "" {
				ac.Repo = pr.Repo
			}
			if ac.Branch == "" {
				ac.Branch = pr.Branch
			}
			ac.PR, ac.PRURL = pr.Number, pr.URL
			switch {
			case pr.Open():
				ac.State = "open"
			case pr.Merged():
				ac.State = "merged"
			case pr.State == core.PRClosed:
				ac.State = "closed"
			}
		}
		if ac.Repo == "" && ac.Branch == "" && ac.Worktree == "" && ac.PRURL == "" {
			continue
		}
		out = append(out, ac)
	}
	return out
}

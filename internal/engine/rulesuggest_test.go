package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// SPEC 0.5 V0.approval-rule-suggest (2, 3): the owner's answers to escalated
// approvals count per project and shape; the fifth allow in a row offers the
// line, and Add rule puts it in the project's approval rules. An approval
// without a shape (the judge did not run) counts for nothing.
func TestApprovalRuleSuggest(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	p := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme", "folder": h.dir})
	if !p.OK {
		t.Fatalf("project.create: %+v", p)
	}
	pid := p.Result.(map[string]any)["id"].(string)
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{"id": pid, "toolApproval": "auto"}); !r.OK {
		t.Fatalf("project.update: %+v", r)
	}
	tid := h.create("mark reviews")
	h.wait(tid, "the first run is done", state(core.Done))

	in := map[string]any{"command": "gh-local-mark review --pr 12"}
	shape := core.ApprovalShape(in)
	if shape == nil {
		t.Fatal("no shape")
	}
	n := 0
	answer := func(withShape, allow bool) {
		t.Helper()
		n++
		d := core.Decision{ID: fmt.Sprintf("d%d", n), Kind: core.DecisionApproval, Assignee: core.Owner, Tool: "Bash", Input: in, JudgeNote: "unknown custom tool", CreatedAt: h.e.Now()}
		if withShape {
			d.Shape = shape
		}
		if _, err := h.e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindDecisionOpened, Thread: tid, Args: d}); err != nil {
			t.Fatal(err)
		}
		if r := h.cmd("thread.answer", tid, core.Args{"decisionId": d.ID, "allow": allow}); !r.OK {
			t.Fatalf("answer: %+v", r)
		}
	}
	project := func() *core.Project {
		h.e.mu.Lock()
		defer h.e.mu.Unlock()
		return h.e.projects[pid]
	}
	for range 4 {
		answer(true, true)
	}
	answer(false, true) // not escalated: not counted
	if got := project().RuleTally[shape.Key].Allows; got != 4 {
		t.Fatalf("allows %d, want 4", got)
	}
	answer(true, false)
	if got := project().RuleTally[shape.Key].Allows; got != 0 {
		t.Fatalf("a deny resets: %d", got)
	}
	for range core.RuleSuggestAfter {
		answer(true, true)
	}
	if !project().SuggestsRule(shape.Key) {
		t.Fatalf("not offered: %+v", project().RuleTally)
	}
	if r := h.cmd(core.KindRuleSuggest, tid, core.Args{"id": pid, "shape": shape.Key, "accept": true}); !r.OK {
		t.Fatalf("add rule: %+v", r)
	}
	if pr := project(); !strings.Contains(pr.ApprovalRules, shape.Rule) || pr.SuggestsRule(shape.Key) {
		t.Fatalf("rules %q", pr.ApprovalRules)
	}
	if ac := h.e.ApprovalContext(tid); !strings.Contains(ac.Rules, shape.Rule) {
		t.Fatalf("the judge does not read the line: %q", ac.Rules)
	}
}

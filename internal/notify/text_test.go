package notify

import (
	"testing"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/push"
)

// V0.notification-polish: a push says what the inbox row says (rows.ts
// rowState and rowMeta): no action id, no "Blocked" before a cause that is
// its own sentence, and a question beside a merge ask leads.
func TestPushSaysWhatTheRowSays(t *testing.T) {
	th := func(state core.State, reason string, change func(*core.Thread)) api.Thread {
		x := &core.Thread{ID: "t1", Title: "Fix lasso"}
		if change != nil {
			change(x)
		}
		return api.Thread{Thread: x, Attention: core.Attention{State: state, Reason: reason}}
	}
	merge := core.Decision{ID: "d1", Kind: core.DecisionEffect, Effect: &core.EffectReq{Action: "pr.merge", Args: map[string]any{"pr": "https://github.com/acme/app/pull/12"}}}
	question := core.Decision{ID: "d2", Kind: core.DecisionAsk, Questions: []core.Question{{Question: "Which colour?"}, {Question: "Which size?"}}}
	for _, c := range []struct {
		name string
		d    api.Thread
		want string
	}{
		{"a question", th(core.Asking, "ask", func(x *core.Thread) { x.Decisions = []core.Decision{question} }), "2 questions · Which colour?"},
		{"a question beside a merge ask", th(core.Asking, "effect", func(x *core.Thread) { x.Decisions = []core.Decision{merge, question} }), "2 questions · Which colour?"},
		{"a merge ask", th(core.Asking, "effect", func(x *core.Thread) { x.Decisions = []core.Decision{merge} }), "Merge #12 · Merge pull request #12"},
		{"a merge ask with a reason", th(core.Asking, "effect", func(x *core.Thread) {
			m := merge
			m.Effect = &core.EffectReq{Action: "pr.merge", Args: merge.Effect.Args, Reason: "CI is green and you said to merge."}
			x.Decisions = []core.Decision{m}
		}), "Merge #12 · CI is green and you said to merge."},
		// V0.owner-words: the brief says what the merge changes, and a risk leads.
		{"a merge ask with a brief", th(core.Asking, "effect", func(x *core.Thread) {
			m := merge
			m.Effect = &core.EffectReq{Action: "pr.merge", Args: merge.Effect.Args, Reason: "CI is green", Brief: &core.MergeBrief{What: "Rows name the change.", Risk: core.RiskLow}}
			x.Decisions = []core.Decision{m}
		}), "Merge #12 · Rows name the change."},
		{"a merge ask of high risk", th(core.Asking, "effect", func(x *core.Thread) {
			m := merge
			m.Effect = &core.EffectReq{Action: "pr.merge", Args: merge.Effect.Args, Brief: &core.MergeBrief{What: "New login.", Risk: core.RiskHigh}}
			x.Decisions = []core.Decision{m}
		}), "Merge #12 · High risk: New login."},
		{"a sensitive merge ask", th(core.Asking, "effect", func(x *core.Thread) {
			m := merge
			m.Effect = &core.EffectReq{Action: "pr.merge", Args: map[string]any{"pr": "https://github.com/acme/app/pull/12", "sensitive": "a migration"}, Brief: &core.MergeBrief{What: "Drops a column."}}
			x.Decisions = []core.Decision{m}
		}), "Merge #12 · Sensitive: Drops a column."},
		{"an update of Fyr", th(core.Asking, "effect", func(x *core.Thread) {
			x.Decisions = []core.Decision{{Kind: core.DecisionEffect, Effect: &core.EffectReq{Action: "fyr.deploy"}}}
		}), "Update Fyr · Update Fyr to a new version"},
		{"another effect", th(core.Asking, "effect", func(x *core.Thread) {
			x.Decisions = []core.Decision{{Kind: core.DecisionEffect, Effect: &core.EffectReq{Action: "issue.close"}}}
		}), "Issue close · Waits for your approval"},
		{"an approval with its command", th(core.Asking, "approval", func(x *core.Thread) {
			x.Decisions = []core.Decision{{Kind: core.DecisionApproval, Tool: "Bash", Input: map[string]any{"command": "git push"}}}
		}), "Approval · Run command: git push"},
		{"an approval without input", th(core.Asking, "approval", func(x *core.Thread) {
			x.Decisions = []core.Decision{{Kind: core.DecisionApproval, Tool: "Write"}}
		}), "Approval · Write file"},
		{"an approval for an offered action", th(core.Asking, "approval", func(x *core.Thread) {
			x.Decisions = []core.Decision{{Kind: core.DecisionApproval, Tool: "mcp__fyr__offer_action", Input: map[string]any{"label": "Write ADR and spec", "on": "thread"}}}
		}), "Approval · Offer action: Write ADR and spec"},
		{"an approval for an external MCP tool", th(core.Asking, "approval", func(x *core.Thread) {
			x.Decisions = []core.Decision{{Kind: core.DecisionApproval, Tool: "mcp__github__get_pr", Input: map[string]any{"title": "Fix typo"}}}
		}), "Approval · Allow GitHub get pr: Fix typo"},
		{"a failure", th(core.Failed, "API error 500", func(x *core.Thread) { x.Failure = &core.Failure{Message: "API error 500"} }), "Failed · API error 500"},
		{"a ready pull request", th(core.Blocked, "Add login: Merge", nil), "Add login: Merge"},
		{"a command to run", th(core.Blocked, "Run: install the driver", nil), "Run: install the driver"},
		{"finished", th(core.Done, "", func(x *core.Thread) { x.Summary = "Both tests pass." }), "Finished · Both tests pass."},
		{"finished without a last line", th(core.Done, "", nil), "Finished"},
	} {
		meta, detail := AttentionDetail(c.d)
		if got := push.PayloadFor("t1", "Fix lasso", string(c.d.Attention.State), meta, detail).Body; got != c.want {
			t.Errorf("%s: body %q, want %q", c.name, got, c.want)
		}
	}
}

// V0.owner-words: the sentence that asks comes before its background. The
// same cases as web/test/rows.test.ts.
func TestQuestionFirst(t *testing.T) {
	long := "The database is at 16 % CPU this week and 33 % the week before. Memory peaks at 48 % of what we pay for, on both machines."
	for _, c := range []struct{ in, want string }{
		{"Which colour?", "Which colour?"},
		{"It is small. Resize it?", "It is small. Resize it?"},
		{long + " Resize it?", "Resize it? " + long},
		{"Resize it? " + long, "Resize it? " + long},
		{long + " Resize it? A restart takes 2 min.", "Resize it? " + long + " A restart takes 2 min."},
		{long + " " + long, long + " " + long},
	} {
		if got := questionFirst(c.in); got != c.want {
			t.Errorf("questionFirst(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The post-reduce order is a contract (after.go): a move must edit this
// list too, and say in its Why which step it now follows and why.
func TestAfterStepsOrder(t *testing.T) {
	t.Parallel()
	want := []string{
		"merge.stale", "branch.rebind", "branch.stale", "merge.mark", "file", "void.ended", "unpark", "then.live",
		"rules", "quota.continue", "overload.retry", "goal.restart", "held.release",
		"done", "void.done", "merge.gate", "settle.land", "then.land", "after.land", "stopped",
		"noprogress", "report.lost", "split", "stop.ask", "notices", "kept.release",
		"wake.done", "settle.done", "settle.goal", "settle.delivered", "merge.text", "title.auto", "shelve.return",
	}
	var got []string
	for _, s := range afterSteps {
		got = append(got, s.Name)
		if s.Why == "" || s.Run == nil {
			t.Errorf("step %q needs a Why and a Run", s.Name)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("afterSteps order:\n got %v\nwant %v", got, want)
	}
}

// void.ended runs before the rules and the retries, not only after done
// (void.done): quota.continue, overload.retry and held.release act only on a
// thread with no open ask, so an ask that is already void must be gone
// before they read the thread.
func TestVoidAskDoesNotBlockQuotaContinue(t *testing.T) {
	at := time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local)
	th, v := &Thread{ID: "t_1", Profile: "antigravity", ActivityAt: at,
		Changes: []Change{{ID: "c_1", Title: "Old work", Phase: PhaseAbandoned}},
		Decisions: []Decision{{ID: "d_1", Kind: DecisionEffect, Assignee: Owner, CreatedAt: at,
			Effect: &EffectReq{Action: FyrMerge, Args: map[string]any{"change": "c_1"}}}},
		Conversation: Conversation{
			Failure: &Failure{Class: ClassQuota, Message: "Individual quota reached. Resets in 2h9m56s.", At: at},
		}}, &View{SeenAt: at}
	resumeAt := QuotaResumeAt(th)
	if resumeAt == nil {
		t.Fatal("no resume time")
	}
	res := step(t, th, v, clockIn(), *resumeAt)
	if len(th.Decisions) != 0 {
		t.Fatalf("the void ask is still open: %+v", th.Decisions)
	}
	if !slices.ContainsFunc(res.Events, func(e Event) bool { return e.Type == "quota.continued" }) {
		t.Fatalf("the void ask kept the quota wait from continuing: %+v", res.Events)
	}
}

// The reducer is pure: no file of package core outside tests reads the
// wall clock; the reduce's now is passed in (Reduced.Now, Taking.Now).
func TestCoreReadsNoWallClock(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fs := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fs, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "time" && (sel.Sel.Name == "Now" || sel.Sel.Name == "Since" || sel.Sel.Name == "Until") {
				t.Errorf("%s: core reads the wall clock (time.%s); take now from the reduce", fs.Position(sel.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}

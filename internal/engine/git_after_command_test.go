package engine

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/meros/fyr/internal/core"
)

// V0.open-work (decision 0053): a command the owner runs (a Run card) may
// merge and push a branch, and a Run card that settles wakes no agent, so
// no run reads git after it. Fyr reads git when the command ends: the branch
// lands before the command's result reduces, and nothing is left open.
func TestCommandEndReadsGit(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	g := &fakeGit{facts: map[string]core.GitFacts{}, ends: map[string][2]bool{}, unknown: map[string]bool{}}
	e.Git = g
	root := t.TempDir()
	wt := filepath.Join(root, "wt-a")
	id := threadIn(t, e, root)
	if _, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindChangeOpen, Thread: id, Args: core.ChangeOpenArgs{Open: core.ChangeOpen{Key: "a", Kind: core.KindCode, Title: "a", Branch: "fix/a", Targets: []string{"repo:github.com/acme/app"}}}}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	core.FindChange(e.threads[id], "a").Workspace = &core.Workspace{Repo: "github.com/acme/app", Path: wt, Branch: "fix/a"}
	e.mu.Unlock()
	g.mu.Lock()
	g.facts[wt] = core.GitFacts{Repo: "github.com/acme/app", Path: wt, Branch: "fix/a", Base: "origin/main", Ahead: 1, Head: "a1"}
	g.mu.Unlock()
	e.observeGit(id, &core.GitFacts{Repo: "github.com/acme/app", Path: root, Branch: "main", Base: "origin/main"})
	if th, _ := e.Thread(id); core.NothingOpen(&th) {
		t.Fatalf("setup: the branch is not open: %+v", th.Changes)
	}
	e.LiveScripts = func(_ context.Context, _ string, _ []string, _ func(string)) (string, int, error) {
		g.end(wt, "fix/a", false, true) // the command merged fix/a into main and pushed it
		return "merged\n", 0, nil
	}
	e.do(id, core.Effect{Kind: core.EffectScript, ScriptFx: &core.ScriptFx{Script: &core.Script{Argv: []string{"sh", "-c", "true"}, Dir: root}}})
	th, _ := e.Thread(id)
	if !core.NothingOpen(&th) {
		t.Fatalf("the branch is still open after the command merged it: %+v", core.OpenWork(&th))
	}
	if c := core.FindChange(&th, "a"); c.Phase != core.PhaseLanded || c.PhaseBy != core.ByObserved {
		t.Fatalf("change after the command: phase %s by %s", c.Phase, c.PhaseBy)
	}
}

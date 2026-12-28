package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// V0.workspace-deps-watch: end-to-end enforced cross-repo Deps (change_open {after},
// workspace {deps}, workspace.dep alias, live manifest after[], already-visible
// Merge Ask pulled into HeldAsks and re-opened on observed merge, pr.merge &
// action.run refusal, and goal.finish clearing CondAfter), plus pure cross-thread
// watch {kind: "changeLanded"} (armed before branch creation, squash-merge
// MergeSHA gating, [Fyr] wake notice delivery, and arm-time already-landed return).
func TestWorkspaceDepsAndCrossThreadWatchEndToEnd(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)

	dirWM := filepath.Join(h.dir, "acme-wm")
	dirBar := filepath.Join(h.dir, "acme-bar")
	dirCfg := filepath.Join(h.dir, "acme-host-config")
	for _, d := range []string{dirWM, dirBar, dirCfg} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pWM := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-wm", "folder": dirWM}).Result.(map[string]any)["id"].(string)
	pBar := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-bar", "folder": dirBar}).Result.(map[string]any)["id"].(string)
	pCfg := h.cmd(core.KindProjectCreate, "", core.Args{"name": "acme-host-config", "folder": dirCfg}).Result.(map[string]any)["id"].(string)

	// Create owner-led multi-project workspace.
	wsID := h.cmd("workspace.create", "", core.Args{"title": "Protocol v1", "projects": []any{pWM, pBar, pCfg}}).Result.(map[string]any)["id"].(string)

	tWM := h.cmd("thread.create", "", core.Args{"cwd": dirWM, "projectId": pWM, "text": "wm protocol", "title": "WM proto", "goalId": wsID}).ThreadID
	tBar := h.cmd("thread.create", "", core.Args{"cwd": dirBar, "projectId": pBar, "text": "bar protocol", "title": "Bar proto", "goalId": wsID}).ThreadID
	tCfg := h.cmd("thread.create", "", core.Args{"cwd": dirCfg, "projectId": pCfg, "text": "host config bump", "title": "Host config", "goalId": wsID}).ThreadID
	for _, tid := range []string{tWM, tBar, tCfg} {
		h.wait(tid, "done", state(core.Done))
	}

	const prWM = "https://github.com/acme/acme-wm/pull/108"
	const prBar = "https://github.com/acme/acme-bar/pull/42"
	now := time.Now()

	// 1. Open WM change + PR #108.
	if txt, isErr := callAs(t, h.e, tWM, "change_open", map[string]any{"title": "WM proto", "branch": "feat/proto", "pr": prWM}); isErr {
		t.Fatalf("open wm change: %s", txt)
	}
	PRWatch{E: h.e}.Observe(tWM, core.PR{
		URL: prWM, Repo: "acme/acme-wm", Number: 108, State: core.PROpen, Checks: core.ChecksPass,
		MergeState: "CLEAN", Head: "aaaa11112222", CheckedAt: &now,
	})

	// 2. acme-host-config arms cross-thread watch BEFORE creating any branch/change of its own!
	watchOut, isErr := callAs(t, h.e, tCfg, "watch", map[string]any{
		"when": map[string]any{"kind": "changeLanded", "change": "acme/acme-wm#108"},
		"then": "notify",
		"note": "Bump acme-wm input in flake.lock",
	})
	if isErr || !strings.Contains(watchOut, "Armed the watch") {
		t.Fatalf("arm changeLanded before branch creation: err=%v out=%s", isErr, watchOut)
	}

	// 3. Open Bar change + PR #42 and open an already-visible Merge Ask BEFORE adding dep.
	if txt, isErr := callAs(t, h.e, tBar, "change_open", map[string]any{"title": "Bar proto", "branch": "feat/bar-proto", "pr": prBar}); isErr {
		t.Fatalf("open bar change: %s", txt)
	}
	PRWatch{E: h.e}.Observe(tBar, core.PR{
		URL: prBar, Repo: "acme/acme-bar", Number: 42, State: core.PROpen, Checks: core.ChecksPass,
		MergeState: "CLEAN", Head: "bbbb33334444", CheckedAt: &now,
	})
	if txt, isErr := callAs(t, h.e, tBar, "change_request", map[string]any{
		"change": prBar, "ask": "merge", "settle": true, "args": map[string]any{"head": "bbbb33334444"},
	}); isErr {
		t.Fatalf("open bar merge ask: %s", txt)
	}
	barBefore, _ := h.e.Thread(tBar)
	if len(barBefore.Decisions) != 1 || len(barBefore.HeldAsks) != 0 {
		t.Fatalf("expected visible merge ask on bar before dep: decisions=%d held=%d", len(barBefore.Decisions), len(barBefore.HeldAsks))
	}

	// 4. Add cross-repo dep via workspace {deps} resolving <project>:<branch> and <owner/repo>#<N>!
	wsText, isErr := callAs(t, h.e, tBar, "workspace", map[string]any{
		"deps": []any{map[string]any{"from": "acme-bar:feat/bar-proto", "after": "acme/acme-wm#108"}},
	})
	if isErr {
		t.Fatalf("workspace deps add: %s", wsText)
	}
	if !strings.Contains(wsText, "after=[") || !strings.Contains(wsText, tWM+"/") {
		t.Fatalf("workspace manifest missing after[]:\n%s", wsText)
	}

	// Cycle via workspace {deps} is cleanly rejected.
	if txt, isErr := callAs(t, h.e, tWM, "workspace", map[string]any{
		"deps": []any{map[string]any{"from": "acme-wm:feat/proto", "after": "acme-bar:feat/bar-proto"}},
	}); !isErr || !strings.Contains(txt, "cycle") {
		t.Fatalf("expected cycle error, got err=%v txt=%s", isErr, txt)
	}

	// 5. Verify already-visible Merge Ask on Bar was pulled into HeldAsks,
	// DTO.Ready is "", and manual pr.merge is refused!
	barAfterDep, _ := h.e.Thread(tBar)
	if len(barAfterDep.Decisions) != 0 || len(barAfterDep.HeldAsks) != 1 {
		t.Fatalf("dep projection must pull visible merge ask into HeldAsks: decisions=%d held=%d", len(barAfterDep.Decisions), len(barAfterDep.HeldAsks))
	}
	if r := h.cmd(core.FyrMerge, tBar, core.Args{"pr": prBar, "head": "bbbb33334444"}); r.OK || !strings.Contains(r.Error, "Waiting for acme-wm #108") {
		t.Fatalf("manual pr.merge must be refused while waiting on upstream: %+v", r)
	}
	if snap := h.e.ThreadsByID([]string{tBar}, true); len(snap) != 1 || snap[0].Changes[0].Ready != "" {
		t.Fatalf("DTO Ready must be empty while CondAfter=pending: %+v", snap[0].Changes)
	}

	// 6. Agent self-attested change_update {phase: "landed"} on WM must NOT unblock Bar or fire watch!
	if _, isErr := callAs(t, h.e, tWM, "change_update", map[string]any{"change": prWM, "phase": "landed"}); isErr {
		t.Fatalf("change_update should succeed (ignoring observed phase)")
	}
	h.e.goalsMoved(tWM)
	barSelfLand, _ := h.e.Thread(tBar)
	if len(barSelfLand.Decisions) != 0 || len(barSelfLand.HeldAsks) != 1 {
		t.Fatalf("self-attested landed must NOT unblock Bar: decisions=%d held=%d", len(barSelfLand.Decisions), len(barSelfLand.HeldAsks))
	}

	// 7. Squash-merge SHA safety: WM merges with MergeSHA == "" -> Bar unblocks (observed merged),
	// BUT tCfg's changeLanded watch waits until MergeSHA is non-empty!
	PRWatch{E: h.e}.Observe(tWM, core.PR{
		URL: prWM, Repo: "acme/acme-wm", Number: 108, State: core.PRMerged, Checks: core.ChecksPass,
		Head: "aaaa11112222", MergeSHA: "", MergedAt: &now, CheckedAt: &now,
	})
	eventually(t, "bar merge ask re-opens when wm merges", func() bool {
		th, _ := h.e.Thread(tBar)
		return len(th.Decisions) == 1 && len(th.HeldAsks) == 0
	})
	cfgNoSHA, _ := h.e.Thread(tCfg)
	if len(cfgNoSHA.DepLanded) != 0 {
		t.Fatalf("DepLanded must wait for non-empty MergeSHA on forge PR: %+v", cfgNoSHA.DepLanded)
	}

	// Now GitHub reports MergeSHA on WM PR #108 -> tCfg's watch fires with mergeSha!
	PRWatch{E: h.e}.Observe(tWM, core.PR{
		URL: prWM, Repo: "acme/acme-wm", Number: 108, State: core.PRMerged, Checks: core.ChecksPass,
		Head: "aaaa11112222", MergeSHA: "deadbeef987654", MergedAt: &now, CheckedAt: &now,
	})
	eventually(t, "tCfg receives DepLanded and fires watch with mergeSha", func() bool {
		th, _ := h.e.Thread(tCfg)
		if len(th.DepLanded) == 0 {
			return false
		}
		evs, _ := h.e.Events(tCfg, 0, 50)
		for _, ev := range evs {
			if strings.Contains(string(ev.Data), "deadbeef987654") && strings.Contains(string(ev.Data), "PR #108") {
				return true
			}
		}
		for _, n := range th.Feed.Queue {
			if strings.Contains(n.What, "deadbeef987654") && strings.Contains(n.What, "PR #108") {
				return true
			}
		}
		return false
	})

	// 8. Zero missed-watch race: arming watch {kind: "changeLanded"} AFTER WM already landed
	// returns the landing fact + mergeSha immediately in the tool response!
	h.wait(tCfg, "done", state(core.Done))
	lateWatch, isErr := callAs(t, h.e, tCfg, "watch", map[string]any{
		"when": map[string]any{"kind": "changeLanded", "change": "acme-wm:feat/proto"},
		"then": "notify",
		"note": "Should return immediately",
	})
	if isErr || !strings.Contains(lateWatch, "Already landed") || !strings.Contains(lateWatch, "deadbeef987654") {
		t.Fatalf("late watch should immediately return landing fact + mergeSha: err=%v out=%s", isErr, lateWatch)
	}

	// 9. change_open {after: [<project>:<branch>]} records cross-repo GoalDep and projects CondAfter;
	// finishing the workspace clears CondAfter so nothing is ever stranded!
	if txt, isErr := callAs(t, h.e, tCfg, "change_open", map[string]any{
		"key": "cfg:bump", "title": "Bump inputs", "branch": "feat/bump", "after": []any{"acme-bar:feat/bar-proto"},
	}); isErr {
		t.Fatalf("change_open with cross-repo after: %s", txt)
	}
	cfgT, _ := h.e.Thread(tCfg)
	if len(cfgT.Changes) != 1 {
		t.Fatalf("expected 1 change on tCfg, got %+v", cfgT.Changes)
	}
	hasAfterPending := false
	for _, k := range cfgT.Changes[0].Conditions {
		if k.Type == core.CondAfter && k.Status == core.CondPending && strings.Contains(k.Reason, "acme-bar #42") {
			hasAfterPending = true
		}
	}
	if !hasAfterPending {
		t.Fatalf("expected projected CondAfter=pending on tCfg change, got conditions=%+v", cfgT.Changes[0].Conditions)
	}

	// 10. workspace.dep wire alias removes and re-adds a dep cleanly.
	barChangeID := barAfterDep.Changes[0].ID
	cfgChangeID := cfgT.Changes[0].ID
	if r := h.cmd("workspace.dep", "", core.Args{
		"id": wsID, "fromThread": tCfg, "fromChange": cfgChangeID, "afterThread": tBar, "afterChange": barChangeID, "remove": true,
	}); !r.OK {
		t.Fatalf("workspace.dep remove: %+v", r)
	}
	cfgAfterRemove, _ := h.e.Thread(tCfg)
	for _, k := range cfgAfterRemove.Changes[0].Conditions {
		if k.Type == core.CondAfter {
			t.Fatalf("CondAfter must be cleared after workspace.dep remove, got %+v", k)
		}
	}
	if r := h.cmd("workspace.dep", "", core.Args{
		"id": wsID, "fromThread": tCfg, "fromChange": cfgChangeID, "afterThread": tBar, "afterChange": barChangeID,
	}); !r.OK {
		t.Fatalf("workspace.dep re-add: %+v", r)
	}

	// Finish workspace -> clears CondAfter on tCfg change immediately!
	if r := h.cmd("workspace.finish", "", core.Args{"id": wsID}); !r.OK {
		t.Fatalf("workspace.finish: %+v", r)
	}
	cfgAfterFinish, _ := h.e.Thread(tCfg)
	for _, k := range cfgAfterFinish.Changes[0].Conditions {
		if k.Type == core.CondAfter {
			t.Fatalf("CondAfter must be cleared when workspace finishes, got %+v", k)
		}
	}

	// Orphaned observed CondAfter safety sweep: even if a stale CondAfter somehow
	// exists outside any open workspace dep, goalsMoved clears it cleanly.
	if _, err := h.e.Apply(core.Input{
		Source: core.Observer(core.ObsHost),
		Kind:   core.KindAfterObserved,
		Thread: tCfg,
		Args:   core.AfterObservedArgs{Change: cfgChangeID, Status: core.CondPending, Reason: "stale"},
	}); err != nil {
		t.Fatalf("inject stale CondAfter: %v", err)
	}
	h.e.goalsMoved(tCfg)
	cfgAfterSweep, _ := h.e.Thread(tCfg)
	for _, k := range cfgAfterSweep.Changes[0].Conditions {
		if k.Type == core.CondAfter {
			t.Fatalf("orphan sweep must clear stale observed CondAfter, got %+v", k)
		}
	}
}

package engine

import (
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
	"github.com/meros/fyr/internal/github"
)

// SPEC 8.4: on an auto-merge repo without scripts/merge-queue.sh, Fyr keeps
// stale-green PRs moving by updating one PR branch at a time per repo (oldest
// ask first) with GitHub's updatePullRequestBranch mutation, re-binding the
// open merge ask to the merge commit Fyr created so CI runs on current main
// and auto-merge lands it once green.

const (
	// BranchUpdateHold bounds how long a single in-flight branch update's CI
	// holds the per-repo serialization slot before another stale PR may go.
	BranchUpdateHold = 45 * time.Minute

	// BranchUpdateRPCTimeout bounds one GitHub update-branch call.
	BranchUpdateRPCTimeout = 30 * time.Second

	// MaxBranchUpdateRetries caps transient GitHub error retries for one
	// (PR, head, main) triple.
	MaxBranchUpdateRetries = 3
)

type branchCand struct {
	core.StaleAsk
	Thread string
}

func (c branchCand) key() string {
	return c.PR + "@" + c.Head + "@" + c.Main
}

type queuedBranch struct {
	Thread string
	PR     string
	Head   string
	Main   string
}

type branchRepoState struct {
	busyPR int
	stale  []branchCand
	queued []queuedBranch
}

func (m *MergeTrain) nudgeBranchUpdate() {
	if m == nil || m.branchNudge == nil {
		return
	}
	select {
	case m.branchNudge <- struct{}{}:
	default:
	}
}

func (m *MergeTrain) branchUpdateLoop(ctx context.Context) {
	t := time.NewTicker(TrainEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.updateStaleBranches(ctx)
		case <-m.branchNudge:
			m.updateStaleBranches(ctx)
		}
	}
}

func (h engineTrainHost) branchUpdateState() (map[string]*branchRepoState, []string) {
	e := h.e
	now := e.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.autoMerge) == 0 {
		return nil, nil
	}
	var folders []string
	for _, p := range e.projects {
		if p.Folder != "" {
			folders = append(folders, p.Folder)
		}
	}
	repos := map[string]*branchRepoState{}
	get := func(repo string) *branchRepoState {
		st := repos[repo]
		if st == nil {
			st = &branchRepoState{}
			repos[repo] = st
		}
		return st
	}
	setBusy := func(repo string, num int) {
		if num <= 0 {
			return
		}
		st := get(repo)
		if st.busyPR == 0 || num < st.busyPR {
			st.busyPR = num
		}
	}
	for _, t := range e.threads {
		if t.ArchivedAt != nil {
			continue
		}
		for _, a := range core.AutoMergeAsks(t) {
			repo := core.RepoKey(a.Repo)
			if !e.autoMerge[repo] {
				continue
			}
			for i := range t.Changes {
				c := &t.Changes[i]
				if c.PR != nil && c.PR.Open() && hasDecisionIDForPR(t.Decisions, a.Decision, c.PR.URL) {
					setBusy(repo, c.PR.Number)
				}
			}
		}
		for i := range t.Changes {
			c := &t.Changes[i]
			if !c.OpenPR() || !c.Phase.InFlight() || c.PR == nil {
				continue
			}
			repo := core.RepoKey(c.PR.Repo)
			if !e.autoMerge[repo] {
				continue
			}
			if c.BranchUpdate != nil && c.BranchUpdate.After > 0 {
				st := get(repo)
				st.queued = append(st.queued, queuedBranch{Thread: t.ID, PR: c.PR.URL, Head: c.PR.Head, Main: c.PR.Main})
			}
			switch {
			case c.InMerge(), c.UpdatingBranch(""):
				setBusy(repo, c.PR.Number)
			case c.BranchUpdate != nil && c.BranchUpdate.Head != "" && core.SameHead(c.PR.Head, c.BranchUpdate.Head) &&
				now.Sub(c.BranchUpdate.At) < BranchUpdateHold &&
				(c.PR.Checks == core.ChecksPending || hasHeldMergeAskOnHead(t, c.PR.URL, c.PR.Head)) &&
				hasLiveMergeAskOnHead(t, c.PR.URL, c.PR.Head):
				setBusy(repo, c.PR.Number)
			}
		}
		for _, s := range core.StaleAutoMergeAsks(t) {
			repo := core.RepoKey(s.Repo)
			if !e.autoMerge[repo] {
				continue
			}
			st := get(repo)
			st.stale = append(st.stale, branchCand{StaleAsk: s, Thread: t.ID})
		}
	}
	return repos, folders
}

func hasDecisionIDForPR(ds []core.Decision, id, url string) bool {
	for _, d := range ds {
		if d.ID == id && d.Effect != nil && d.Effect.Args["pr"] == url {
			return true
		}
	}
	return false
}

func hasHeldMergeAskOnHead(t *core.Thread, url, head string) bool {
	for _, d := range t.HeldAsks {
		if d.Kind == core.DecisionEffect && d.Effect != nil && d.Effect.Action == core.FyrMerge &&
			d.Effect.Args["pr"] == url && core.SameHead(head, strArg(d.Effect.Args["head"])) {
			return true
		}
	}
	return false
}

func hasLiveMergeAskOnHead(t *core.Thread, url, head string) bool {
	for _, d := range slices.Concat(t.HeldAsks, t.Decisions) {
		if d.Kind == core.DecisionEffect && d.Effect != nil && d.Effect.Action == core.FyrMerge &&
			d.Effect.Args["pr"] == url && core.SameHead(head, strArg(d.Effect.Args["head"])) {
			return true
		}
	}
	return false
}

func strArg(v any) string {
	s, _ := v.(string)
	return s
}

func (m *MergeTrain) markBranchSkip(key string) {
	if m.branchSkip == nil {
		m.branchSkip = map[string]bool{}
	}
	m.branchSkip[key] = true
}

func (m *MergeTrain) applyBranchUpdate(threadID string, a core.BranchUpdateArgs) error {
	_, err := m.trainEngine.Apply(core.Input{
		Source: core.Observer(core.ObsHost),
		Kind:   core.KindBranchUpdate,
		Thread: threadID,
		Args:   a,
	})
	return err
}

// updateStaleBranches updates at most one stale-green PR per auto-merge repo
// that has no scripts/merge-queue.sh merge train.
func (m *MergeTrain) updateStaleBranches(ctx context.Context) {
	if m.trainEngine == nil || m.trainEngine.allFrozen() {
		return
	}
	f := m.trainEngine.forge()
	if f == nil {
		return
	}
	m.branchMu.Lock()
	defer m.branchMu.Unlock()

	repos, folders := m.trainEngine.branchUpdateState()
	if len(repos) == 0 {
		return
	}
	trainDirs := map[string]string{}
	for _, dir := range folders {
		if repo := m.trainRepoOf(dir); repo != "" && trainDirs[repo] == "" {
			trainDirs[repo] = dir
		}
	}

	for _, repo := range slices.Sorted(maps.Keys(repos)) {
		if ctx.Err() != nil {
			return
		}
		st := repos[repo]
		if trainDirs[repo] != "" {
			// This repo uses scripts/merge-queue.sh; never update branches here.
			for _, q := range st.queued {
				_ = m.applyBranchUpdate(q.Thread, core.BranchUpdateArgs{PR: q.PR, OldHead: q.Head, Main: q.Main, Phase: core.BranchUpdateAbort})
			}
			continue
		}

		var eligible []branchCand
		eligiblePR := map[string]bool{}
		for _, c := range st.stale {
			if c.Updating {
				continue
			}
			if c.Updates >= core.MaxBranchUpdates || m.branchSkip[c.key()] {
				continue
			}
			eligible = append(eligible, c)
			eligiblePR[c.PR] = true
		}
		slices.SortStableFunc(eligible, func(a, b branchCand) int {
			if cmp := a.AskedAt.Compare(b.AskedAt); cmp != 0 {
				return cmp
			}
			return a.Number - b.Number
		})

		// Clear stale queue marks on PRs that are no longer eligible.
		for _, q := range st.queued {
			if !eligiblePR[q.PR] {
				_ = m.applyBranchUpdate(q.Thread, core.BranchUpdateArgs{PR: q.PR, OldHead: q.Head, Main: q.Main, Phase: core.BranchUpdateAbort})
			}
		}

		if st.busyPR > 0 {
			for _, c := range eligible {
				if c.QueuedAfter != st.busyPR {
					_ = m.applyBranchUpdate(c.Thread, core.BranchUpdateArgs{
						PR: c.PR, OldHead: c.Head, Main: c.Main, After: st.busyPR, Phase: core.BranchUpdateQueue,
					})
				}
			}
			continue
		}
		if len(eligible) == 0 {
			continue
		}

		first := eligible[0]
		for _, c := range eligible[1:] {
			if c.QueuedAfter != first.Number {
				_ = m.applyBranchUpdate(c.Thread, core.BranchUpdateArgs{
					PR: c.PR, OldHead: c.Head, Main: c.Main, After: first.Number, Phase: core.BranchUpdateQueue,
				})
			}
		}

		if err := m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
			PR: first.PR, OldHead: first.Head, Main: first.Main, Phase: core.BranchUpdateStart,
		}); err != nil {
			continue
		}

		uctx, cancel := context.WithTimeout(ctx, BranchUpdateRPCTimeout)
		newHead, err := f.UpdateBranch(uctx, first.PR, first.Head)
		cancel()

		switch {
		case err == nil && newHead != "" && !core.SameHead(newHead, first.Head):
			if aerr := m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
				PR: first.PR, OldHead: first.Head, NewHead: newHead, Main: first.Main, Phase: core.BranchUpdateDone,
			}); aerr != nil {
				log.Printf("auto-merge: record branch update #%d (%s): %v", first.Number, repo, aerr)
			} else {
				log.Printf("auto-merge: updated #%d (%s) with main: %s → %s", first.Number, repo, shortCommit(first.Head), shortCommit(newHead))
			}

		case err == nil:
			// GitHub accepted updatePullRequestBranch without error yet still
			// reported the pre-update headRefOid (async merge commit creation
			// or read-replica lag). Keep BranchUpdate active so the next PR
			// poll rebinds the merge ask instead of closing it as "the head moved".
			m.markBranchSkip(first.key())
			_ = m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
				PR: first.PR, OldHead: first.Head, Main: first.Main, Phase: core.BranchUpdateAccepted,
			})
			m.trainEngine.kickPR(first.Thread)
			log.Printf("auto-merge: #%d (%s) branch update accepted; waiting for new head on next poll", first.Number, repo)

		case github.BranchAlreadyUpToDate(err):
			m.markBranchSkip(first.key())
			_ = m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
				PR: first.PR, OldHead: first.Head, Main: first.Main, Phase: core.BranchUpdateAbort,
			})
			log.Printf("auto-merge: #%d (%s) already up to date with main; leaving for owner", first.Number, repo)

		case github.BranchConflict(err):
			m.markBranchSkip(first.key())
			_ = m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
				PR: first.PR, OldHead: first.Head, Main: first.Main, Phase: core.BranchUpdateConflict,
			})
			log.Printf("auto-merge: #%d (%s) conflicts with main; closed merge ask", first.Number, repo)
			if len(eligible) > 1 {
				m.nudgeBranchUpdate()
			}

		case github.BranchHeadMoved(err):
			_ = m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
				PR: first.PR, OldHead: first.Head, Main: first.Main, Phase: core.BranchUpdateAbort,
			})
			m.trainEngine.kickPR(first.Thread)
			log.Printf("auto-merge: #%d (%s) head moved before branch update", first.Number, repo)

		case errors.Is(err, ghclient.ErrBudget):
			_ = m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
				PR: first.PR, OldHead: first.Head, Main: first.Main, Phase: core.BranchUpdateAbort,
			})

		case github.GitHubTrouble(err):
			_ = m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
				PR: first.PR, OldHead: first.Head, Main: first.Main, Phase: core.BranchUpdateAbort,
			})
			if m.branchTries == nil {
				m.branchTries = map[string]int{}
			}
			m.branchTries[first.key()]++
			tries := m.branchTries[first.key()]
			if tries >= MaxBranchUpdateRetries {
				m.markBranchSkip(first.key())
			}
			log.Printf("auto-merge: update #%d (%s) transient error (%d/%d): %v", first.Number, repo, tries, MaxBranchUpdateRetries, err)

		default:
			m.markBranchSkip(first.key())
			_ = m.applyBranchUpdate(first.Thread, core.BranchUpdateArgs{
				PR: first.PR, OldHead: first.Head, Main: first.Main, Phase: core.BranchUpdateAbort,
			})
			log.Printf("auto-merge: cannot update #%d (%s) with main: %v", first.Number, repo, err)
			if len(eligible) > 1 {
				m.nudgeBranchUpdate()
			}
		}
	}
}

func shortCommit(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

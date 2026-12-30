package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/meros/fyr/internal/core"
)

// fakeForge is a Forge whose methods a test sets; a method left nil fails.
// With e and t set, a call under e.mu fails the test, as guardDeps
// checks the func dependencies.
type fakeForge struct {
	e *Engine
	t *testing.T

	merge        func(ctx context.Context, url, method, head string) (string, error)
	rerun        func(ctx context.Context, url string) (string, error)
	createPR     func(ctx context.Context, req PRCreate) (string, error)
	mergeFacts   func(ctx context.Context, url string, diff bool) (core.MergeFacts, string, error)
	commitStatus func(ctx context.Context, repo, sha, name string) (string, error)
	activeRuns   func(ctx context.Context, repo, sha string, workflows []string) ([]string, error)
	coverRuns    func(repo string, ids []string) error
	cancelRun    func(ctx context.Context, repo, id string) error
	updateBranch func(ctx context.Context, url, expectedHead string) (string, error)
	mergedHeads  func(ctx context.Context, cs []core.RepoCommit) (map[core.RepoCommit]bool, error)
}

func (f *fakeForge) MergedHeads(ctx context.Context, cs []core.RepoCommit) (map[core.RepoCommit]bool, error) {
	f.check("MergedHeads")
	if f.mergedHeads == nil {
		return nil, errNotSet
	}
	return f.mergedHeads(ctx, cs)
}

var errNotSet = errors.New("fakeForge: not set")

func (f *fakeForge) check(name string) {
	if f.e == nil || f.t == nil {
		return
	}
	if h, ok := f.e.mu.Holder(); ok && h.Goroutine == goid() {
		f.t.Errorf("Forge.%s was called under e.mu (taken at %s)", name, h.Where)
	}
}

func (f *fakeForge) MergeChecked(ctx context.Context, url, method, head string) (string, error) {
	f.check("MergeChecked")
	if f.merge == nil {
		return "", errNotSet
	}
	return f.merge(ctx, url, method, head)
}

func (f *fakeForge) RerunFailed(ctx context.Context, url string) (string, error) {
	f.check("RerunFailed")
	if f.rerun == nil {
		return "", errNotSet
	}
	return f.rerun(ctx, url)
}

func (f *fakeForge) CreatePR(ctx context.Context, req PRCreate) (string, error) {
	f.check("CreatePR")
	if f.createPR == nil {
		return "", errNotSet
	}
	return f.createPR(ctx, req)
}

func (f *fakeForge) MergeFacts(ctx context.Context, url string, diff bool) (core.MergeFacts, string, error) {
	f.check("MergeFacts")
	if f.mergeFacts == nil {
		return core.MergeFacts{}, "", errNotSet
	}
	return f.mergeFacts(ctx, url, diff)
}

func (f *fakeForge) CommitStatus(ctx context.Context, repo, sha, name string) (string, error) {
	f.check("CommitStatus")
	if f.commitStatus == nil {
		return "", errNotSet
	}
	return f.commitStatus(ctx, repo, sha, name)
}

func (f *fakeForge) ActiveRuns(ctx context.Context, repo, sha string, workflows []string) ([]string, error) {
	f.check("ActiveRuns")
	if f.activeRuns == nil {
		return nil, errNotSet
	}
	return f.activeRuns(ctx, repo, sha, workflows)
}

func (f *fakeForge) CoverRuns(repo string, ids []string) error {
	f.check("CoverRuns")
	if f.coverRuns == nil {
		return errNotSet
	}
	return f.coverRuns(repo, ids)
}

func (f *fakeForge) CancelRun(ctx context.Context, repo, id string) error {
	f.check("CancelRun")
	if f.cancelRun == nil {
		return errNotSet
	}
	return f.cancelRun(ctx, repo, id)
}

func (f *fakeForge) UpdateBranch(ctx context.Context, url, expectedHead string) (string, error) {
	f.check("UpdateBranch")
	if f.updateBranch == nil {
		return "", errNotSet
	}
	return f.updateBranch(ctx, url, expectedHead)
}

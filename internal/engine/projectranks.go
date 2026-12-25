package engine

import "sync/atomic"

// projectRanks is each thread's project and that project's priority, published
// for the slot pool and the cgroup tree, which read it under their own locks.
type projectRanks struct{ p atomic.Pointer[projectView] }

type projectView struct {
	rank    map[string]int    // the non-zero ones
	project map[string]string // thread id → project id
}

func (r *projectRanks) rank(thread string) int {
	if v := r.p.Load(); v != nil {
		return v.rank[thread]
	}
	return 0
}

// project is thread's project id, "" for none: the pool shares the host
// between projects by it (V0.queue-fast-fair).
func (r *projectRanks) project(thread string) string {
	if v := r.p.Load(); v != nil {
		return v.project[thread]
	}
	return ""
}

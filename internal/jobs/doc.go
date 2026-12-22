// Package jobs is the job tracker: a record per slot hold and per heavy
// command, measured from the thread's cgroup (or its process tree), the
// classes it learns from them, and the view GET /api/load shows. The cgroup
// files themselves are read by internal/cgroup.
package jobs

package cgroup

// Control is a host's job control as the sampler and the guard's wiring ask
// it: whether a thread's work is paused, whether it holds a given pid, whether
// its frozen job or undeclared work has no process left, and the tick that
// follows the holders. *JobGroups (the cgroup tree) and *ProcStops (the
// process table) are one each.
type Control interface {
	Frozen(thread string) bool
	Holds(thread string, pid int) bool
	JobEmpty(thread string) bool
	UndeclaredEmpty(thread string) bool
	Tick(held []string)
}

// Package hostload reads the host's load and answers GET /api/load: the
// Sampler (per-thread CPU and memory, the pressure signals, the slowdown,
// the job records, leftovers, services and undeclared work, each tick), the
// guard's Mechanism on top of it (Mechanism over the cgroup tree,
// ProcMechanism over the process table) and the job hints a heavy command
// gets. The cgroup tree itself, the job groups and the process stops are
// internal/cgroup.
package hostload

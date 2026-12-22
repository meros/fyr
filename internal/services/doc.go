// Package services finds a thread's services (a dev server, a dev stack, a
// compose project's containers) in its cgroup or process tree, keeps what they
// hold, and gives admission and the gate hook what to reserve and tell.
package services

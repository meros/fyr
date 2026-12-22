// Package leftovers finds the processes a thread left running (in its cgroup,
// or under its CLI in the process table), applies the policy that ends them,
// keeps the owner's and the agent's keeps, and reads the ports a thread
// listens on.
package leftovers

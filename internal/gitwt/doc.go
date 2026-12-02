// Package gitwt reads and prepares git checkouts for Fyr: the branch facts of
// a checkout (the git observer, #35), the worktrees Fyr makes for a change
// (V0.change-worktree), and the git side of a trans-host handover (decision
// 0039). The agent manager and the engine both use it, so the engine does not
// import the agent package for git (V0.engine-boundaries).
package gitwt

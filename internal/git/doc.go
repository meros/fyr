// Package git is how Fyr runs git: one command builder with the environment
// every call shares (no prompt, C locale, optional locks off for a look, ssh
// in batch mode for a fetch), and on it the reads Fyr makes of a checkout:
// its worktrees and a thread's branch diff.
package git

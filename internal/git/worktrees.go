package git

import "strings"

// Worktree is one entry of `git worktree list --porcelain`.
type Worktree struct {
	Path   string
	Branch string // without refs/heads/; "" when detached
	Head   string
	Locked bool
}

// ParseWorktrees reads the output of `git worktree list --porcelain`. The
// first entry is the main checkout.
func ParseWorktrees(porcelain string) []Worktree {
	var out []Worktree
	for _, ln := range strings.Split(porcelain, "\n") {
		if p, ok := strings.CutPrefix(ln, "worktree "); ok {
			out = append(out, Worktree{Path: p})
			continue
		}
		if len(out) == 0 {
			continue
		}
		w := &out[len(out)-1]
		switch {
		case strings.HasPrefix(ln, "branch refs/heads/"):
			w.Branch = strings.TrimPrefix(ln, "branch refs/heads/")
		case strings.HasPrefix(ln, "HEAD "):
			w.Head = strings.TrimPrefix(ln, "HEAD ")
		case ln == "locked" || strings.HasPrefix(ln, "locked "):
			w.Locked = true
		}
	}
	return out
}

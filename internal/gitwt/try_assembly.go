package gitwt

// Ephemeral detached _try-<ws-short> worktree assembly for multi-repo local
// integration (decision 0054, V0.workspace-stacks-try-ship).
//
// Always assembles into <repo>/.claude/worktrees/_try-<ws-short> on a detached
// HEAD — never mutates or locks an agent's live worktree even when a repo has
// only 1 active branch. Merges branches sequentially (never octopus merge) and
// aborts cleanly on conflict.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/meros/fyr/internal/git"
)

// TryPrefix starts every ephemeral workspace try worktree folder name inside
// WorktreeDir (<repo>/.claude/worktrees/_try-<ws-short>).
const TryPrefix = "_try-"

// IsTryWorktree reports whether path is an ephemeral workspace try worktree
// (<repo>/.claude/worktrees/_try-*) or a path inside one.
func IsTryWorktree(path string) bool {
	if path == "" {
		return false
	}
	clean := filepath.Clean(path)
	for {
		base := filepath.Base(clean)
		parent := filepath.Dir(clean)
		if strings.HasPrefix(base, TryPrefix) &&
			filepath.Base(parent) == "worktrees" &&
			filepath.Base(filepath.Dir(parent)) == ".claude" {
			return true
		}
		if parent == clean {
			return false
		}
		clean = parent
	}
}

// TryWorktreeShort derives the short folder suffix for a workspace ID (e.g.
// "goal_a1b2c3d4e5f60708" -> "a1b2c3d4").
func TryWorktreeShort(wsID string) string {
	s := strings.TrimSpace(wsID)
	s = strings.TrimPrefix(s, "goal_")
	s = strings.TrimPrefix(s, "ws_")
	s = strings.Trim(unsafeSlug.ReplaceAllString(s, "-"), "-.")
	if len(s) > 8 {
		s = s[:8]
	}
	if s == "" {
		return "ws"
	}
	return s
}

// TryWorktreePath returns <main>/.claude/worktrees/_try-<ws-short>.
func TryWorktreePath(main, wsID string) string {
	return filepath.Join(main, WorktreeDir, TryPrefix+TryWorktreeShort(wsID))
}

// TryBranch names one active workspace branch to include in a repo's _try assembly.
type TryBranch struct {
	ThreadID     string
	ChangeID     string
	ProjectName  string
	Branch       string
	WorktreePath string
}

// TryAssembleReq describes a single repository's _try-<ws-short> assembly.
type TryAssembleReq struct {
	RepoDir        string
	WorkspaceID    string
	Branches       []TryBranch // deterministic order
	AllowDirtyHead bool        // only honored when len(Branches) == 1
}

// TryDirtyInfo names one dirty branch that prevented clean assembly.
type TryDirtyInfo struct {
	ProjectName string `json:"projectName,omitempty"`
	Branch      string `json:"branch"`
	ThreadID    string `json:"threadId,omitempty"`
	ChangeID    string `json:"changeId,omitempty"`
	DirtyFiles  int    `json:"dirtyFiles"`
}

// TryDirtyError is returned when one or more branches have uncommitted edits.
// MultiBranch is true when 2+ branches are being combined (hard refusal);
// false when 1 branch is dirty and AllowDirtyHead was not set.
type TryDirtyError struct {
	MultiBranch bool           `json:"multiBranch"`
	Dirty       []TryDirtyInfo `json:"dirty"`
}

func (e *TryDirtyError) Error() string {
	if len(e.Dirty) == 0 {
		return "branch has uncommitted files"
	}
	d := e.Dirty[0]
	label := d.Branch
	if d.ProjectName != "" {
		label = fmt.Sprintf("%s (%s)", d.ProjectName, d.Branch)
	}
	if e.MultiBranch {
		if len(e.Dirty) > 1 {
			return fmt.Sprintf("%s (+%d more) has uncommitted files — commit before combining branches", label, len(e.Dirty)-1)
		}
		return fmt.Sprintf("%s has uncommitted files — commit before combining branches", label)
	}
	return fmt.Sprintf("%s has uncommitted files not in HEAD", label)
}

// TryConflictError is returned when sequential merging into _try-<ws-short> hits
// a conflict. The worktree is cleanly aborted before returning.
type TryConflictError struct {
	RepoDir         string   `json:"repoDir"`
	ProjectName     string   `json:"projectName,omitempty"`
	BranchA         string   `json:"branchA"`
	BranchB         string   `json:"branchB"`
	ConflictedFiles []string `json:"conflictedFiles"`
}

func (e *TryConflictError) Error() string {
	where := e.RepoDir
	if e.ProjectName != "" {
		where = e.ProjectName
	}
	return fmt.Sprintf("merge conflict in %s combining %s and %s (%s)", where, e.BranchA, e.BranchB, strings.Join(e.ConflictedFiles, ", "))
}

// TryAssembleResult reports the assembled detached _try-<ws-short> worktree.
type TryAssembleResult struct {
	WorktreePath string
	AssembledSHA string
	BaseRef      string
	BranchHeads  map[string]string // "<thread>/<change>" -> full branch HEAD SHA
}

// RepoHeadSHA returns the current full HEAD commit SHA of dir if it is a git
// checkout, or "" otherwise.
func RepoHeadSHA(ctx context.Context, dir string) string {
	if dir == "" {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sha, err := runGit(cctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(sha)
}

// AssembleTry assembles req.Branches sequentially into a detached worktree at
// <main>/.claude/worktrees/_try-<ws-short>.
func AssembleTry(ctx context.Context, req TryAssembleReq) (TryAssembleResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if strings.TrimSpace(req.RepoDir) == "" {
		return TryAssembleResult{}, errors.New("try assembly needs a repository folder")
	}
	if len(req.Branches) == 0 {
		return TryAssembleResult{}, errors.New("try assembly needs at least one branch")
	}
	common, err := runGit(ctx, req.RepoDir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return TryAssembleResult{}, fmt.Errorf("%s is not a git repository: %w", req.RepoDir, err)
	}
	if filepath.Base(common) != ".git" {
		return TryAssembleResult{}, fmt.Errorf("%s is a bare repository", req.RepoDir)
	}
	main := filepath.Dir(common)

	// 1. Dirty-file honesty check before touching _try-<ws-short>.
	var dirtyList []TryDirtyInfo
	for _, b := range req.Branches {
		if b.WorktreePath == "" {
			continue
		}
		if fi, statErr := os.Stat(b.WorktreePath); statErr != nil || !fi.IsDir() {
			continue
		}
		st, stErr := git.Output(ctx, b.WorktreePath, "status", "--porcelain")
		if stErr != nil {
			continue
		}
		st = strings.TrimRight(st, "\n")
		if st != "" {
			dirtyList = append(dirtyList, TryDirtyInfo{
				ProjectName: b.ProjectName,
				Branch:      b.Branch,
				ThreadID:    b.ThreadID,
				ChangeID:    b.ChangeID,
				DirtyFiles:  len(strings.Split(st, "\n")),
			})
		}
	}
	if len(dirtyList) > 0 {
		if len(req.Branches) >= 2 {
			return TryAssembleResult{}, &TryDirtyError{MultiBranch: true, Dirty: dirtyList}
		}
		if !req.AllowDirtyHead {
			return TryAssembleResult{}, &TryDirtyError{MultiBranch: false, Dirty: dirtyList}
		}
	}

	// 2. Resolve every branch's full commit SHA upfront.
	branchSHAs := make([]string, len(req.Branches))
	branchHeads := make(map[string]string, len(req.Branches))
	for i, b := range req.Branches {
		var sha string
		if b.WorktreePath != "" {
			if fi, statErr := os.Stat(b.WorktreePath); statErr == nil && fi.IsDir() {
				sha, err = runGit(ctx, b.WorktreePath, "rev-parse", "HEAD")
			}
		}
		if sha == "" {
			sha, err = runGit(ctx, main, "rev-parse", "--verify", "refs/heads/"+b.Branch)
			if err != nil {
				sha, err = runGit(ctx, main, "rev-parse", "--verify", b.Branch+"^{commit}")
			}
		}
		if err != nil || strings.TrimSpace(sha) == "" {
			return TryAssembleResult{}, fmt.Errorf("cannot resolve branch %q in %s: %w", b.Branch, main, err)
		}
		sha = strings.TrimSpace(sha)
		branchSHAs[i] = sha
		if b.ThreadID != "" && b.ChangeID != "" {
			branchHeads[b.ThreadID+"/"+b.ChangeID] = sha
		}
	}

	// 3. Keep .claude/worktrees/ excluded from main repo git status.
	if err := exclude(common); err != nil {
		log.Printf("gitwt: %s not excluded from git status: %v", WorktreeDir, err)
	}

	// 4. Determine base ref (origin default branch if available, else local default).
	baseRef := tryBase(ctx, main)

	// 5. Create or cleanly reset _try-<ws-short> on detached HEAD at baseRef.
	wtPath := TryWorktreePath(main, req.WorkspaceID)
	registered := false
	if out, werr := runGit(ctx, main, "worktree", "list", "--porcelain"); werr == nil {
		for _, w := range git.ParseWorktrees(out) {
			if filepath.Clean(w.Path) == filepath.Clean(wtPath) {
				registered = true
				break
			}
		}
	}
	if registered {
		if _, err := os.Stat(wtPath); err != nil {
			// Prunable registration whose directory disappeared.
			runGit(ctx, main, "worktree", "prune")
			registered = false
		}
	}
	if registered {
		_, _ = runGit(ctx, wtPath, "merge", "--abort")
		if _, err := runGit(ctx, wtPath, "reset", "--hard"); err != nil {
			return TryAssembleResult{}, fmt.Errorf("reset %s: %w", wtPath, err)
		}
		if _, err := runGit(ctx, wtPath, "clean", "-fd"); err != nil {
			return TryAssembleResult{}, fmt.Errorf("clean %s: %w", wtPath, err)
		}
		if _, err := runGit(ctx, wtPath, "checkout", "--detach", baseRef); err != nil {
			return TryAssembleResult{}, fmt.Errorf("checkout %s in %s: %w", baseRef, wtPath, err)
		}
	} else {
		if _, err := os.Stat(wtPath); err == nil {
			_ = os.RemoveAll(wtPath)
		}
		_, _ = runGit(ctx, main, "worktree", "prune")
		if err := os.MkdirAll(filepath.Dir(wtPath), 0o755); err != nil {
			return TryAssembleResult{}, fmt.Errorf("mkdir %s: %w", filepath.Dir(wtPath), err)
		}
		if _, err := runGit(ctx, main, "worktree", "add", "--detach", wtPath, baseRef); err != nil {
			return TryAssembleResult{}, fmt.Errorf("worktree add %s: %w", wtPath, err)
		}
	}

	// 6. Merge branches sequentially in deterministic order (never octopus merge).
	mergedLabel := baseRef
	for i, b := range req.Branches {
		if _, err := runGit(ctx, wtPath, "-c", "user.name=Fyr", "-c", "user.email=fyr@local", "merge", "--no-edit", branchSHAs[i]); err != nil {
			conflicted := conflictedFiles(ctx, wtPath)
			_, _ = runGit(ctx, wtPath, "merge", "--abort")
			_, _ = runGit(ctx, wtPath, "reset", "--hard")
			_, _ = runGit(ctx, wtPath, "clean", "-fd")
			if len(conflicted) > 0 {
				return TryAssembleResult{}, &TryConflictError{
					RepoDir:         main,
					ProjectName:     b.ProjectName,
					BranchA:         mergedLabel,
					BranchB:         b.Branch,
					ConflictedFiles: conflicted,
				}
			}
			return TryAssembleResult{}, fmt.Errorf("merge %s into %s: %w", b.Branch, wtPath, err)
		}
		if i == 0 {
			mergedLabel = b.Branch
		} else {
			mergedLabel = mergedLabel + " + " + b.Branch
		}
	}

	assembledSHA, err := runGit(ctx, wtPath, "rev-parse", "HEAD")
	if err != nil {
		return TryAssembleResult{}, fmt.Errorf("rev-parse HEAD in %s: %w", wtPath, err)
	}
	return TryAssembleResult{
		WorktreePath: wtPath,
		AssembledSHA: strings.TrimSpace(assembledSHA),
		BaseRef:      baseRef,
		BranchHeads:  branchHeads,
	}, nil
}

// tryBase returns origin's default branch if already fetched locally, else local
// main/master/HEAD. Never blocks on a network fetch.
func tryBase(ctx context.Context, main string) string {
	if _, err := runGit(ctx, main, "remote", "get-url", "origin"); err == nil {
		if d, err := runGit(ctx, main, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && d != "" {
			return d
		}
		for _, b := range []string{"origin/main", "origin/master"} {
			if _, err := runGit(ctx, main, "rev-parse", "--verify", "--quiet", b); err == nil {
				return b
			}
		}
	}
	for _, b := range []string{"main", "master"} {
		if _, err := runGit(ctx, main, "rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
			return b
		}
	}
	return "HEAD"
}

func conflictedFiles(ctx context.Context, wtPath string) []string {
	out, err := git.Output(ctx, wtPath, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil
	}
	var files []string
	for _, ln := range strings.Split(strings.TrimSpace(out), "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			files = append(files, ln)
		}
	}
	return files
}

// RemoveTryWorktree force-removes <main>/.claude/worktrees/_try-<ws-short> for
// the repository containing repoDir. Safe and idempotent if already absent.
func RemoveTryWorktree(ctx context.Context, repoDir, wsID string) error {
	if repoDir == "" || wsID == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	common, err := runGit(cctx, repoDir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || filepath.Base(common) != ".git" {
		return nil
	}
	main := filepath.Dir(common)
	wtPath := TryWorktreePath(main, wsID)
	if _, err := os.Stat(wtPath); err != nil {
		_, _ = runGit(cctx, main, "worktree", "prune")
		return nil
	}
	if _, err := runGit(cctx, main, "worktree", "remove", "--force", wtPath); err != nil {
		// Fallback if directory was partially broken.
		if rmErr := os.RemoveAll(wtPath); rmErr != nil {
			return err
		}
		_, _ = runGit(cctx, main, "worktree", "prune")
	}
	return nil
}

// PruneOrphanTryWorktrees force-removes any _try-* worktrees under repoDirs
// whose short workspace ID is not in activeShortIDs and for which busyPath
// returns false. Returns the list of removed worktree paths.
func PruneOrphanTryWorktrees(ctx context.Context, repoDirs []string, activeShortIDs map[string]bool, busyPath func(path string) bool) []string {
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	seenMain := map[string]bool{}
	var removed []string
	for _, dir := range repoDirs {
		if dir == "" {
			continue
		}
		common, err := runGit(cctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil || filepath.Base(common) != ".git" {
			continue
		}
		main := filepath.Dir(common)
		if seenMain[main] {
			continue
		}
		seenMain[main] = true
		wtRoot := filepath.Join(main, WorktreeDir)
		entries, err := os.ReadDir(wtRoot)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !strings.HasPrefix(ent.Name(), TryPrefix) {
				continue
			}
			shortID := strings.TrimPrefix(ent.Name(), TryPrefix)
			wtPath := filepath.Join(wtRoot, ent.Name())
			if activeShortIDs[shortID] {
				continue
			}
			if busyPath != nil && busyPath(wtPath) {
				continue
			}
			if _, err := runGit(cctx, main, "worktree", "remove", "--force", wtPath); err != nil {
				if os.RemoveAll(wtPath) != nil {
					continue
				}
				_, _ = runGit(cctx, main, "worktree", "prune")
			}
			removed = append(removed, wtPath)
		}
	}
	return removed
}

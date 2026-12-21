package engine

// The host's checks of a delivery (V0.delivered, decision 0052): what core
// cannot read from its own records. Each kind Fyr can check on this host has
// one adapter here: git for a push, the file system for a file written, the
// thread table for a handoff. Core reads a landed change and a Run card's
// exit itself.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
)

// deliveryCheckTimeout bounds one check: git and stat answer at once.
const deliveryCheckTimeout = 10 * time.Second

// maxDigest is the largest file whose digest a check reads; a larger one
// is checked by its size alone.
const maxDigest = 64 << 20

// CheckDelivery checks kind and ref on this host for thread th and returns
// the ref as Fyr names it and what it found (the proof). A kind core checks
// itself, or one nobody can check, passes through unchanged.
func (e *Engine) CheckDelivery(ctx context.Context, th string, kind core.DeliveryKind, ref string) (string, string, error) {
	if !kind.HostChecked() {
		return ref, "", nil
	}
	t, ok := e.Thread(th)
	if !ok {
		return "", "", fmt.Errorf("no thread %s", th)
	}
	ctx, cancel := context.WithTimeout(ctx, deliveryCheckTimeout)
	defer cancel()
	switch kind {
	case core.DeliveredPushed:
		return checkPushed(ctx, deliveryDirs(t), ref)
	case core.DeliveredWrote:
		return checkWrote(t.Cwd, ref)
	case core.DeliveredHandoff:
		if strings.HasPrefix(ref, "t_") {
			o, ok := e.Thread(ref)
			if !ok {
				return "", "", fmt.Errorf("no thread %s on this host: give the thread's id from thread_new, or name the person who has the rest", ref)
			}
			return ref, fmt.Sprintf("thread %q", o.Title), nil
		}
		return ref, "", nil
	}
	return ref, "", nil
}

// deliveryDirs are the folders a push of the thread may be in: its own,
// then each change's workspace.
func deliveryDirs(t core.Thread) []string {
	dirs := []string{t.Cwd}
	for _, c := range t.Changes {
		if c.Workspace != nil && c.Workspace.Path != "" {
			dirs = append(dirs, c.Workspace.Path)
		}
	}
	return dirs
}

// checkPushed finds ref (a commit or a branch) in one of dirs and the
// remote-tracking branches that contain it, as git last fetched or pushed
// them: Fyr does not fetch, so a push from this host shows at once.
func checkPushed(ctx context.Context, dirs []string, ref string) (string, string, error) {
	if ref == "" {
		ref = "HEAD"
	}
	if strings.HasPrefix(ref, "-") {
		return "", "", errors.New("ref is a commit or a branch")
	}
	found := false
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}").Output()
		if err != nil {
			continue
		}
		found = true
		sha := strings.TrimSpace(string(out))
		out, err = exec.CommandContext(ctx, "git", "-C", dir, "branch", "-r", "--format=%(refname:short)", "--contains", sha).Output()
		if err != nil {
			continue
		}
		remotes := strings.Fields(string(out))
		if len(remotes) == 0 {
			continue
		}
		return sha[:min(12, len(sha))], "on " + pickRemote(remotes), nil
	}
	if !found {
		return "", "", fmt.Errorf("no commit %s in this thread's folder or its worktrees", ref)
	}
	return "", "", fmt.Errorf("commit %s is on no remote branch: push it first (Fyr reads the remote-tracking branches; it does not fetch)", ref)
}

// pickRemote is the branch a push is best named by: a default branch
// first, else the first.
func pickRemote(rs []string) string {
	for _, want := range []string{"/main", "/master"} {
		for _, r := range rs {
			if strings.HasSuffix(r, want) {
				return r
			}
		}
	}
	return rs[0]
}

// checkWrote finds the file at ref (relative to the thread's folder) and
// returns its absolute path, its size and the start of its digest.
func checkWrote(cwd, ref string) (string, string, error) {
	p := ref
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	p = filepath.Clean(p)
	fi, err := os.Stat(p)
	if err != nil {
		return "", "", fmt.Errorf("no file at %s", p)
	}
	if fi.IsDir() {
		return p, "a folder", nil
	}
	proof := sizeText(fi.Size())
	if fi.Mode().IsRegular() && fi.Size() <= maxDigest { // never a pipe or a device: it would block
		f, err := os.Open(p)
		if err != nil {
			return "", "", fmt.Errorf("cannot read %s: %v", p, err)
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return "", "", fmt.Errorf("cannot read %s: %v", p, err)
		}
		proof += ", sha256 " + hex.EncodeToString(h.Sum(nil))[:12]
	}
	return p, proof, nil
}

// sizeText is a size in a few characters.
func sizeText(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f kB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

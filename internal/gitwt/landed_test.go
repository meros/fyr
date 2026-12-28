package gitwt

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// work that landed without its commits is merged
// (V0.landed-by-proof): a branch rebased or cherry-picked onto main by its
// content, and a branch merged into the local main and deleted, whose merge
// main's reflog shows and origin holds. A branch with work of its own, an
// empty commit, a worktree with uncommitted changes, a merge older than the
// change and a merge never pushed are not.
func TestGitEndLandedByProof(t *testing.T) {
	work, run := gitRepo(t)
	var g Git
	write := func(d, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(d, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	end := func(branch string, since time.Time) (bool, bool) {
		t.Helper()
		gone, merged, known := g.End(work, branch, "origin/HEAD", "", since)
		if !known {
			t.Fatalf("%s: not known", branch)
		}
		return gone, merged
	}

	// Cherry-picked onto main by its content, the branch kept with its own commit.
	run(work, "checkout", "-q", "-b", "picked")
	write(work, "a.txt", "a")
	run(work, "add", "a.txt")
	run(work, "commit", "-q", "-m", "a")
	run(work, "checkout", "-q", "main")
	if _, merged := end("picked", time.Time{}); merged {
		t.Fatal("a branch with work of its own reads as merged")
	}
	run(work, "commit", "-q", "--allow-empty", "-m", "base moves on")
	run(work, "cherry-pick", "picked")
	run(work, "push", "-q", "origin", "main")
	if gone, merged := end("picked", time.Time{}); gone || !merged {
		t.Fatalf("cherry-picked onto main: gone %v merged %v", gone, merged)
	}

	// Its worktree holds uncommitted changes: not merged.
	wt := filepath.Join(t.TempDir(), "wt")
	run(work, "worktree", "add", "-q", wt, "picked")
	write(wt, "b.txt", "uncommitted")
	if _, merged := end("picked", time.Time{}); merged {
		t.Fatal("a branch whose worktree has uncommitted changes reads as merged")
	}
	os.Remove(filepath.Join(wt, "b.txt"))
	if _, merged := end("picked", time.Time{}); !merged {
		t.Fatal("the clean worktree no longer reads as merged")
	}

	// An empty commit matches every other by content: never merged.
	run(work, "branch", "empty", "origin/main~1")
	run(work, "checkout", "-q", "empty")
	run(work, "commit", "-q", "--allow-empty", "-m", "nothing")
	run(work, "checkout", "-q", "main")
	if _, merged := end("empty", time.Time{}); merged {
		t.Fatal("an empty commit reads as merged by content")
	}

	// Merged into the local main and deleted: merged once origin holds it.
	before := time.Now().Add(-time.Minute)
	run(work, "checkout", "-q", "-b", "gonework")
	write(work, "c.txt", "c")
	run(work, "add", "c.txt")
	run(work, "commit", "-q", "-m", "c")
	run(work, "checkout", "-q", "main")
	run(work, "merge", "-q", "--no-ff", "-m", "merge gonework", "gonework")
	run(work, "branch", "-q", "-d", "gonework")
	if gone, merged := end("gonework", before); !gone || merged {
		t.Fatalf("merged locally, not pushed: gone %v merged %v", gone, merged)
	}
	run(work, "push", "-q", "origin", "main")
	if gone, merged := end("gonework", before); !gone || !merged {
		t.Fatalf("merged locally and pushed, branch deleted: gone %v merged %v", gone, merged)
	}
	// A change made after that merge, on a branch of the same name, is not proven by it.
	if _, merged := end("gonework", time.Now().Add(time.Hour)); merged {
		t.Fatal("an older merge of the same name proves a newer change")
	}
	// A branch deleted without a merge is gone, not merged.
	run(work, "branch", "spike")
	run(work, "branch", "-q", "-D", "spike")
	if gone, merged := end("spike", before); !gone || merged {
		t.Fatalf("deleted without a merge: gone %v merged %v", gone, merged)
	}
}

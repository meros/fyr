package github

// V0.workflow-scope: GitHub refuses a merge of a PR that edits
// .github/workflows/ by an OAuth login without the workflow scope. Fyr
// reads its gh login's scopes once (the X-OAuth-Scopes header of one
// GET /user, kept an hour) and a PR's file paths only when that scope is
// missing (kept per head), so a PR it cannot merge never gets Fyr's Merge.
//
// A token whose answers carry no X-OAuth-Scopes header (a fine-grained
// token, a GitHub App's) has no scopes to read: Fyr cannot tell, and does
// not hold the merge on a guess. When GitHub then refuses a merge for the
// scope, Fyr learns it from the refusal and holds every later such PR
// until the host restarts.

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// ScopeRecheck is how long Fyr trusts the scopes it read; the owner may
// widen the login (gh auth refresh -s workflow) in the meantime.
const ScopeRecheck = time.Hour

// scopeFailRecheck is how long a failed read of the scopes waits before
// the next try.
const scopeFailRecheck = 10 * time.Minute

// workflowScope is the scope GitHub needs to merge a PR that edits
// .github/workflows/.
const workflowScope = "workflow"

// workflowDir is the folder whose files need workflowScope.
const workflowDir = ".github/workflows/"

type scopeState struct {
	read    bool      // a read answered
	known   bool      // the answer carried X-OAuth-Scopes
	scopes  []string  // its scopes
	at      time.Time // when it was read (or failed)
	learned bool      // a merge was refused for the workflow scope
}

var (
	scopeMu sync.Mutex
	scope   scopeState
	// prWorkflows is whether a PR at a head edits .github/workflows/, by
	// "url@head"; bounded, cleared when full.
	prWorkflows = map[string]bool{}
)

const prWorkflowsMax = 500

// resetScopes forgets what Fyr read (tests).
func resetScopes() {
	scopeMu.Lock()
	scope = scopeState{}
	prWorkflows = map[string]bool{}
	scopeMu.Unlock()
}

// lacksWorkflow reports whether Fyr's gh login cannot merge a PR that
// edits workflows: its scopes, read once, lack the workflow scope, or a
// merge was refused for it. A login whose scopes Fyr cannot read counts as
// able, so the merge is not held on a guess.
func lacksWorkflow(ctx context.Context, gh ghclient.Runner) bool {
	scopeMu.Lock()
	s := scope
	scopeMu.Unlock()
	if s.learned {
		return true
	}
	now := nowCache()
	fresh := !s.at.IsZero() && (s.read && now.Sub(s.at) < ScopeRecheck || !s.read && now.Sub(s.at) < scopeFailRecheck)
	if !fresh {
		s = readScopes(ctx, gh, now)
		scopeMu.Lock()
		s.learned = scope.learned
		scope = s
		scopeMu.Unlock()
	}
	if s.learned {
		return true
	}
	return s.known && !hasScope(s.scopes, workflowScope)
}

// readScopes reads the login's scopes from the header of GET /user.
func readScopes(ctx context.Context, gh ghclient.Runner, now time.Time) scopeState {
	out, err := gh(ctx, "api", "-i", "user")
	if err != nil {
		return scopeState{at: now}
	}
	v, ok := ghclient.HTTPHeader(out, "X-OAuth-Scopes")
	if !ok {
		// No HTTP head (a runner that does not answer -i), or a token
		// with no scopes to read (fine-grained, a GitHub App's).
		return scopeState{read: true, at: now}
	}
	var list []string
	for _, f := range strings.Split(v, ",") {
		if f = strings.TrimSpace(f); f != "" {
			list = append(list, f)
		}
	}
	return scopeState{read: true, known: true, scopes: list, at: now}
}

func hasScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if strings.EqualFold(s, want) {
			return true
		}
	}
	return false
}

// missingScope is the scope Fyr's login lacks to merge the PR at head, or
// "": the workflow scope when the PR edits .github/workflows/ and the
// login lacks it. Its files are read only then, once per head.
func missingScope(ctx context.Context, gh ghclient.Runner, url, head string) string {
	if head == "" || !lacksWorkflow(ctx, gh) {
		return ""
	}
	edits, ok := editsWorkflows(ctx, gh, url, head)
	if !ok || !edits {
		return ""
	}
	return workflowScope
}

// editsWorkflows reports whether the PR's files at head add, change,
// remove or rename a file under .github/workflows/; ok is false when the
// read failed.
func editsWorkflows(ctx context.Context, gh ghclient.Runner, url, head string) (bool, bool) {
	key := url + "@" + head
	scopeMu.Lock()
	v, hit := prWorkflows[key]
	scopeMu.Unlock()
	if hit {
		return v, true
	}
	repo, n, okURL := core.ParsePR(url)
	k := core.RepoKey(repo)
	if !okURL || k == "" {
		return false, false
	}
	out, err := gh(ctx, "api", "--paginate", "repos/"+k+"/pulls/"+strconv.Itoa(n)+"/files?per_page=100",
		"--jq", ".[] | .filename, (.previous_filename // empty)")
	if err != nil {
		return false, false
	}
	edits := false
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), workflowDir) {
			edits = true
			break
		}
	}
	scopeMu.Lock()
	if len(prWorkflows) >= prWorkflowsMax {
		prWorkflows = map[string]bool{}
	}
	prWorkflows[key] = edits
	scopeMu.Unlock()
	return edits, true
}

// noteScopeRefusal learns from GitHub's refusal of a merge that the login
// lacks the workflow scope, for a token whose scopes Fyr cannot read.
func noteScopeRefusal(err error) {
	if err == nil || !ScopeRefusal(err.Error()) {
		return
	}
	scopeMu.Lock()
	scope.learned = true
	scopeMu.Unlock()
}

// ScopeRefusal reports GitHub's refusal of a change to a workflow file by a
// login without the workflow scope.
func ScopeRefusal(text string) bool {
	return strings.Contains(text, "without `workflow` scope")
}

package github

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// V0.workflow-scope: the poller marks a PR that edits .github/workflows/
// when Fyr's login lacks the workflow scope. It reads the scopes once and
// the PR's files only when the scope is missing, once per head.
func TestFetchMarksWorkflowPRWithoutTheScope(t *testing.T) {
	const view = `{"state":"OPEN","headRefOid":"7333251aa","baseRefName":"main","mergeStateStatus":"CLEAN",
		"statusCheckRollup":[{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS"}]}`
	const url = "https://github.com/acme/app/pull/8"
	head := func(scopes string) string {
		return "HTTP/2.0 200 OK\r\nX-Oauth-Scopes: " + scopes + "\r\nContent-Type: application/json\r\n\r\n{}"
	}
	files := "api --paginate repos/acme/app/pulls/8/files"
	cases := []struct {
		name, user, files, want string
		readsFiles              bool
	}{
		{"no workflow scope, edits a workflow", head("gist, read:org, repo"), "README.md\n.github/workflows/pr.yml\n", "workflow", true},
		{"no workflow scope, renames a workflow away", head("repo"), "ci/old.yml\n.github/workflows/old.yml\n", "workflow", true},
		{"no workflow scope, no workflow file", head("repo"), "README.md\n", "", true},
		{"a classic token with no scopes", head(""), ".github/workflows/pr.yml\n", "workflow", true},
		{"workflow scope", head("repo, workflow"), ".github/workflows/pr.yml\n", "", false},
		{"fine-grained or app token: no header", "HTTP/2.0 200 OK\r\nContent-Type: application/json\r\n\r\n{}", ".github/workflows/pr.yml\n", "", false},
	}
	for _, c := range cases {
		resetScopes()
		s := &scripted{out: map[string]string{"pr view": view, "api -i user": c.user, files: c.files}}
		for range 2 {
			p, err := Fetch(context.Background(), s.run, url)
			if err != nil {
				t.Fatal(err)
			}
			if p.MissingScope != c.want {
				t.Errorf("%s: missingScope %q, want %q", c.name, p.MissingScope, c.want)
			}
		}
		if n := s.count("api -i user"); n != 1 {
			t.Errorf("%s: the scopes were read %d times", c.name, n)
		}
		want := 0
		if c.readsFiles {
			want = 1
		}
		if n := s.count(files); n != want {
			t.Errorf("%s: the files were read %d times, want %d", c.name, n, want)
		}
	}
	resetScopes()
}

// A token with no scopes to read: GitHub's refusal teaches Fyr, and the
// next merge of a workflow PR is refused before gh runs the merge.
func TestMergeLearnsTheScopeFromGitHubsRefusal(t *testing.T) {
	defer resetScopes()
	resetScopes()
	const url = "https://github.com/acme/app/pull/88"
	refusal := errors.New("GraphQL: refusing to allow an OAuth App to create or update workflow `.github/workflows/pr.yml` without `workflow` scope (mergePullRequest)")
	s := &scripted{out: map[string]string{
		"pr view":     `{"state":"OPEN","mergeStateStatus":"CLEAN","mergeable":"MERGEABLE","headRefOid":"` + headA + `",` + greenRollup + `}`,
		"api -i user": "HTTP/2.0 200 OK\r\n\r\n{}",
		"api --paginate repos/acme/app/pulls/88/files": ".github/workflows/pr.yml\n"},
		err: map[string]error{"pr merge": refusal}}
	if _, err := MergeChecked(context.Background(), s.run, url, "squash", headA); err == nil || !ScopeRefusal(err.Error()) {
		t.Fatalf("first merge: %v", err)
	}
	_, err := MergeChecked(context.Background(), s.run, url, "squash", headA)
	if err == nil || !strings.Contains(err.Error(), "lacks the workflow scope") || s.count("pr merge") != 1 {
		t.Fatalf("second merge: %v, gh ran the merge %d times", err, s.count("pr merge"))
	}
	// the poller marks the PR from now on
	if p, _ := Fetch(context.Background(), s.run, url); p.MissingScope != "workflow" {
		t.Fatalf("poller: %q", p.MissingScope)
	}
}

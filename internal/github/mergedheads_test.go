package github

import (
	"context"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/core"
)

// which branch tips are the head of a merged PR is one query for every repo
// (V0.settled-open-changes): a PR that only holds the commit, or that is
// closed or open, is no proof, and neither is a commit GitHub does not know.
func TestMergedHeadsOneQuery(t *testing.T) {
	sha := func(c string) string { return strings.Repeat(c, 40) }
	calls, query := 0, ""
	gh := func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		query = strings.Join(args, " ")
		return []byte(`{"data":{
		 "r0":{
		  "c0":{"associatedPullRequests":{"nodes":[{"state":"MERGED","headRefOid":"` + sha("a") + `"}]}},
		  "c1":{"associatedPullRequests":{"nodes":[{"state":"MERGED","headRefOid":"` + sha("f") + `"},{"state":"CLOSED","headRefOid":"` + sha("b") + `"},{"state":"OPEN","headRefOid":"` + sha("b") + `"}]}},
		  "c2":null},
		 "r1":{"c3":{"associatedPullRequests":{"nodes":[{"state":"MERGED","headRefOid":"` + sha("d") + `"}]}}}}}`), nil
	}
	c := newClient(gh, gh, nil, nil)
	got, err := c.MergedHeads(context.Background(), []core.RepoCommit{
		{Repo: "acme/app", SHA: sha("a")}, {Repo: "acme/app", SHA: sha("b")}, {Repo: "acme/app", SHA: sha("c")}, {Repo: "acme/lib", SHA: sha("d")},
		{Repo: `acme/x") { evil }`, SHA: sha("e")}, {Repo: "acme/app", SHA: `"evil`},
	})
	if err != nil || calls != 1 {
		t.Fatalf("calls %d err %v", calls, err)
	}
	if strings.Contains(query, "evil") {
		t.Fatalf("query %s", query)
	}
	if len(got) != 2 || !got[core.RepoCommit{Repo: "acme/app", SHA: sha("a")}] || !got[core.RepoCommit{Repo: "acme/lib", SHA: sha("d")}] {
		t.Fatalf("got %v", got)
	}
	if got, err := c.MergedHeads(context.Background(), nil); err != nil || len(got) != 0 || calls != 1 {
		t.Fatalf("nothing to ask: %v %v, %d calls", got, err, calls)
	}
}

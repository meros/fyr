package github

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// V0.fresh-ci: the batched read names main's tip on each PR that lands on
// it, when the green pull_request run was created, the main a merge
// train's local/test names, and a merged PR's merge-commit parent.
func TestBatchReadsMainAndTheGreensBase(t *testing.T) {
	gc := testClient()
	batch := `{"data":{"repository":{
	  "main":{"name":"main","target":{"oid":"c0ffee0000000000000000000000000000000001","committedDate":"2026-12-01T10:00:00Z"}},
	  "p0":{"state":"OPEN","headRefOid":"h1","baseRefName":"main","mergeCommit":null,
	    "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
	      {"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS","checkSuite":{"workflowRun":{"event":"pull_request","createdAt":"2026-12-01T09:00:00Z","workflow":{"name":"pr"}}}},
	      {"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"SUCCESS","checkSuite":{"workflowRun":{"event":"pull_request","createdAt":"2026-12-01T11:00:00Z","workflow":{"name":"pr"}}}},
	      {"__typename":"StatusContext","context":"local/test","state":"SUCCESS","description":"passed in merge train 0123456789ab on main c0ffee000000 (600s): #1 #2"}]}}}}]}},
	  "p1":{"state":"MERGED","headRefOid":"h2","baseRefName":"feature","mergeCommit":{"oid":"m2","parents":{"nodes":[{"oid":"m1"}]}},"commits":{"nodes":[]}}}}}`
	gh := func(context.Context, ...string) ([]byte, error) { return []byte(batch), nil }
	views, err := fetchViews(context.Background(), gh, "o/r", []string{"https://github.com/o/r/pull/1", "https://github.com/o/r/pull/2"})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := gc.fromView(context.Background(), gh, "https://github.com/o/r/pull/1", "o/r", 1, views["https://github.com/o/r/pull/1"], time.Now())
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if p.Main != "c0ffee0000000000000000000000000000000001" || p.MainAt == nil || !p.MainAt.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) ||
		p.CIAt == nil || !p.CIAt.Equal(want) || p.CIBase != "c0ffee000000" {
		t.Fatalf("main %q at %v, ci at %v base %q", p.Main, p.MainAt, p.CIAt, p.CIBase)
	}
	var v2 map[string]any
	_ = json.Unmarshal(views["https://github.com/o/r/pull/2"], &v2)
	if _, ok := v2["main"]; ok {
		t.Fatalf("a PR on another base got main: %v", v2)
	}
	q, _, _ := gc.fromView(context.Background(), gh, "https://github.com/o/r/pull/2", "o/r", 2, views["https://github.com/o/r/pull/2"], time.Now())
	if q.MergeSHA != "m2" || q.MergeParent != "m1" {
		t.Fatalf("merge %q parent %q", q.MergeSHA, q.MergeParent)
	}
}

// A green that is not a pull_request run (a push run tests the head alone)
// tells no base.
func TestCIBaseIgnoresPushRuns(t *testing.T) {
	at := time.Now()
	base, when := ciBase(nil, []Check{{Name: "test", State: "pass", RunEvent: "push", RunCreatedAt: &at}})
	if base != "" || when != nil {
		t.Fatalf("base %q at %v", base, when)
	}
}

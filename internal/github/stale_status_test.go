package github

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// V0.stale-check-status (SPEC 5.10): GitHub can keep a check run's status at
// IN_PROGRESS after the run ended. Its conclusion and its end time say that
// it finished; a check that runs, or that was started again, stays pending.
func TestStaleCheckStatus(t *testing.T) {
	const wf = `"__typename":"CheckRun","workflowName":"Checks","name":"changed"`
	const ended = `"startedAt":"2026-12-28T19:42:16Z","completedAt":"2026-12-28T19:42:22Z"`
	stale := func(concl string) string {
		return `{` + wf + `,"status":"IN_PROGRESS","conclusion":"` + concl + `",` + ended + `}`
	}
	other := `{"__typename":"CheckRun","workflowName":"Checks","name":"test","status":"COMPLETED","conclusion":"SUCCESS",` + ended + `}`
	cases := []struct {
		name   string
		rollup []string
		want   core.Checks
		done   int
	}{
		{"a finished check with a stale status passed", []string{stale("SUCCESS"), other}, core.ChecksPass, 2},
		{"a failure stays a failure", []string{stale("FAILURE"), other}, core.ChecksFail, 2},
		{"a running check, as gh prints no end time", []string{`{` + wf + `,"status":"IN_PROGRESS","conclusion":"","startedAt":"2026-12-28T19:42:16Z","completedAt":"0001-01-01T00:00:00Z"}`, other}, core.ChecksPending, 1},
		{"a running check, as GraphQL prints no end time", []string{`{` + wf + `,"status":"IN_PROGRESS","conclusion":null,"startedAt":"2026-12-28T19:42:16Z","completedAt":null}`, other}, core.ChecksPending, 1},
		{"a conclusion with no end time", []string{`{` + wf + `,"status":"IN_PROGRESS","conclusion":"SUCCESS","startedAt":"2026-12-28T19:42:16Z"}`, other}, core.ChecksPending, 1},
		{"an end time with no conclusion", []string{`{` + wf + `,"status":"IN_PROGRESS","conclusion":"",` + ended + `}`, other}, core.ChecksPending, 1},
		{"started again: the end is the earlier attempt's", []string{`{` + wf + `,"status":"IN_PROGRESS","conclusion":"SUCCESS","startedAt":"2026-12-28T21:08:50Z","completedAt":"2026-12-28T19:42:22Z"}`, other}, core.ChecksPending, 1},
		{"queued again with the earlier attempt's result", []string{`{` + wf + `,"status":"QUEUED","conclusion":"SUCCESS",` + ended + `}`, other}, core.ChecksPending, 1},
		{"a rerun runs beside the stale record", []string{stale("SUCCESS"), `{` + wf + `,"status":"IN_PROGRESS","conclusion":"","startedAt":"2026-12-28T21:08:50Z"}`, other}, core.ChecksPending, 1},
		{"a rerun is queued beside the stale record", []string{stale("SUCCESS"), `{` + wf + `,"status":"QUEUED","conclusion":""}`, other}, core.ChecksPending, 2},
		{"a rerun failed beside the stale record", []string{stale("SUCCESS"), `{` + wf + `,"status":"COMPLETED","conclusion":"FAILURE","startedAt":"2026-12-28T21:08:50Z","completedAt":"2026-12-28T21:09:00Z"}`, other}, core.ChecksFail, 2},
	}
	for _, c := range cases {
		view := `{"state":"OPEN","mergeStateStatus":"CLEAN","headRefOid":"abcdef0","statusCheckRollup":[` + strings.Join(c.rollup, ",") + `]}`
		p, err := testClient().fetchPR(context.Background(), fakeGh(view), "https://github.com/acme/app/pull/1")
		if err != nil {
			t.Fatal(err)
		}
		if p.Checks != c.want || p.ChecksDone != c.done {
			t.Errorf("%s: checks %s, %d done; want %s, %d", c.name, p.Checks, p.ChecksDone, c.want, c.done)
		}
	}
}

// V0.stale-check-status: the batched read asks for the end time and keeps it.
func TestBatchReadsTheEndOfACheck(t *testing.T) {
	if !strings.Contains(prFields, "completedAt") {
		t.Error("the batched query does not read completedAt")
	}
	const pr = `{"state":"OPEN","headRefOid":"h1","commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
	  {"__typename":"CheckRun","name":"changed","status":"IN_PROGRESS","conclusion":"SUCCESS","startedAt":"2026-12-28T19:42:16Z","completedAt":"2026-12-28T19:42:22Z","checkSuite":{"workflowRun":{"workflow":{"name":"Checks"}}}}]}}}}]}}`
	var b batchPR
	if err := json.Unmarshal([]byte(pr), &b); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(b.view())
	p, _, err := testClient().fromView(context.Background(), fakeGh(""), "https://github.com/acme/app/pull/1", "acme/app", 1, out, time.Now())
	if err != nil || p.Checks != core.ChecksPass {
		t.Fatalf("%+v %v", p, err)
	}
}

// V0.stale-check-status: the PR tab and the host's last look before a merge
// read the check as the poll does.
func TestDetailAndMergeReadAStaleStatus(t *testing.T) {
	const view = `{"state":"OPEN","mergeable":"MERGEABLE","mergeStateStatus":"CLEAN","headRefOid":"abcdef0","statusCheckRollup":[
	  {"__typename":"CheckRun","name":"changed","workflowName":"Checks","status":"IN_PROGRESS","conclusion":"%s","startedAt":"2026-12-28T19:42:16Z","completedAt":"2026-12-28T19:42:22Z"}]}`
	for concl, want := range map[string]core.Checks{"SUCCESS": core.ChecksPass, "FAILURE": core.ChecksFail} {
		d, err := testClient().fetchDetail(context.Background(), fakeGh(strings.Replace(view, "%s", concl, 1)), "https://github.com/acme/app/pull/1")
		if err != nil {
			t.Fatal(err)
		}
		if d.Checked != want {
			t.Errorf("%s: checked %s, want %s", concl, d.Checked, want)
		}
		if got := MergeBlock(d); concl == "SUCCESS" && got != "" {
			t.Errorf("MergeBlock %q", got)
		}
	}
}

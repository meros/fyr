package github

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// V0.train-covered-runs: a passed merge train stands in for the jobs of the
// runs Fyr recorded, whatever they are called, while they run and after Fyr
// cancelled them. The poll, the PR's detail and the last look before the
// merge agree, also after a restart. Everything else counts as before.
func TestPassedTrainStandsInForItsRuns(t *testing.T) {
	now := time.Date(2026, 12, 30, 17, 0, 0, 0, time.UTC)
	kv := &memKV{}
	if err := restart(kv, &now).CoverRuns("acme/app", []string{"77"}); err != nil {
		t.Fatal(err)
	}
	gc := restart(kv, &now)
	job := func(run, name, status, concl string) string {
		return `{"__typename":"CheckRun","workflowName":"Checks","name":"` + name + `","status":"` + status + `","conclusion":"` + concl +
			`","detailsUrl":"https://github.com/acme/app/actions/runs/` + run + `/job/5"}`
	}
	done := func(run, name, concl string) string { return job(run, name, "COMPLETED", concl) }
	train := func(state string) string {
		return `{"__typename":"StatusContext","context":"local/test","state":"` + state + `"}`
	}
	for _, c := range []struct {
		name   string
		rollup []string
		want   core.Checks
		failed []string
	}{
		{"the cancelled jobs of a covered run", []string{done("77", "Clippy", "SUCCESS"), done("77", "Tests 1/6", "CANCELLED"), done("77", "Tests 3/6", "CANCELLED"), train("SUCCESS")}, core.ChecksPass, nil},
		{"recorded, and not cancelled yet", []string{job("77", "Tests 1/6", "IN_PROGRESS", ""), job("77", "Tests 2/6", "QUEUED", ""), train("SUCCESS")}, core.ChecksPass, nil},
		{"a job of a covered run that failed", []string{done("77", "Clippy", "FAILURE"), done("77", "Tests 1/6", "CANCELLED"), train("SUCCESS")}, core.ChecksFail, []string{"Clippy"}},
		{"a cancelled run Fyr did not record", []string{done("78", "Tests 1/6", "CANCELLED"), train("SUCCESS")}, core.ChecksFail, []string{"Tests 1/6"}},
		{"another workflow still running", []string{done("77", "Tests 1/6", "CANCELLED"), job("78", "scan", "IN_PROGRESS", ""), train("SUCCESS")}, core.ChecksPending, nil},
		{"a new head: a new run and no status", []string{done("79", "Tests 1/6", "CANCELLED")}, core.ChecksFail, []string{"Tests 1/6"}},
		{"no green status on the head", []string{done("77", "Tests 1/6", "CANCELLED")}, core.ChecksFail, []string{"Tests 1/6"}},
		{"the status turned red", []string{done("77", "Tests 1/6", "CANCELLED"), train("FAILURE")}, core.ChecksFail, []string{"Tests 1/6", "local/test"}},
		{"a job named test, with no record", []string{done("78", "test", "CANCELLED"), train("SUCCESS")}, core.ChecksPass, nil},
	} {
		gh := fakeGh(`{"state":"OPEN","mergeStateStatus":"UNSTABLE","headRefOid":"abcdef0","statusCheckRollup":[` + strings.Join(c.rollup, ",") + `]}`)
		const url = "https://github.com/acme/app/pull/1"
		p, err := gc.fetchPR(context.Background(), gh, url)
		if err != nil {
			t.Fatal(err)
		}
		if p.Checks != c.want || !slices.Equal(p.FailedChecks, c.failed) {
			t.Errorf("%s: checks %s, failed %v; want %s, %v", c.name, p.Checks, p.FailedChecks, c.want, c.failed)
		}
		d, err := gc.fetchDetail(context.Background(), gh, url)
		if err != nil {
			t.Fatal(err)
		}
		if d.Checked != c.want || c.want == core.ChecksPass && MergeBlock(d) != "" {
			t.Errorf("%s: the detail reads %s, block %q; want %s", c.name, d.Checked, MergeBlock(d), c.want)
		}
	}
	now = now.Add(CoveredKeep)
	if gc.runCovered("acme/app", "https://github.com/acme/app/actions/runs/77/job/5") {
		t.Error("the record never expires")
	}
}

// The batched poll asks for a check's link, which names its run.
func TestBatchViewKeepsTheRunOfACheck(t *testing.T) {
	gc := testClient()
	if err := gc.CoverRuns("Acme/App", []string{"77"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prFields, "detailsUrl") {
		t.Fatal("the batched read does not ask for detailsUrl")
	}
	const pr = `{"state":"OPEN","headRefOid":"h1","commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
	  {"__typename":"CheckRun","name":"Tests 1/6","status":"COMPLETED","conclusion":"CANCELLED","detailsUrl":"https://github.com/acme/app/actions/runs/77/job/5","checkSuite":{"workflowRun":{"workflow":{"name":"Checks"}}}},
	  {"__typename":"StatusContext","context":"local/test","state":"SUCCESS"}]}}}}]}}`
	var b batchPR
	if err := json.Unmarshal([]byte(pr), &b); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(b.view())
	p, _, err := gc.fromView(context.Background(), fakeGh(""), "https://github.com/acme/app/pull/1", "acme/app", 1, out, time.Now())
	if err != nil || p.Checks != core.ChecksPass {
		t.Fatalf("%+v %v", p, err)
	}
}

// Only the runs of the workflows the gate covers are listed for the cancel.
func TestActiveRunsOfCoveredWorkflows(t *testing.T) {
	gc := newClient(fakeGh("77 .github/workflows/checks.yml\n78 .github/workflows/scan.yml\n79 .github/workflows/checks.yml@refs/pull/1/merge\n"), nil, nil, nil)
	got, err := gc.ActiveRuns(context.Background(), "acme/app", "h1", []string{"checks.yml"})
	if err != nil || !slices.Equal(got, []string{"77", "79"}) {
		t.Fatalf("%v %v", got, err)
	}
}

type brokenKV struct{ memKV }

func (*brokenKV) SetKV(string, string) error { return errors.New("disk full") }

// A record that a restart would lose is no record.
func TestCoverRunsFailsWithoutTheStore(t *testing.T) {
	now := time.Now()
	gc := restart(&brokenKV{}, &now)
	if gc.CoverRuns("acme/app", []string{"77"}) == nil || gc.runCovered("acme/app", "https://github.com/acme/app/actions/runs/77/job/5") {
		t.Fatal("recorded without the store")
	}
}

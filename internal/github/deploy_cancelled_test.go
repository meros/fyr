package github

import (
	"context"
	"testing"
)

// V0.deploy-cancelled-not-failed: a deployment whose run GitHub cancelled
// (a newer merge superseded it in the environment's concurrency group) is
// not a failure: it reads as cancelled, and the run is read once.
func TestCancelledRunIsNotAFailure(t *testing.T) {
	gc := testClient()
	b := &byArgs{out: map[string]string{
		"repos/o/r/deployments?sha=m1":                     `[{"id": 5, "sha": "m1", "environment": "dev"}]`,
		"deployments/5/statuses":                           `[{"state": "error", "log_url": "https://github.com/o/r/actions/runs/55/job/66"}]`,
		"repos/o/r/actions/runs/55":                        `{"id": 55, "status": "completed", "conclusion": "cancelled"}`,
		"repos/o/r/deployments?environment=dev&per_page=1": `[{"id": 5, "sha": "m1", "environment": "dev"}]`,
	}}
	for i := 0; i < 3; i++ {
		d, err := gc.fetchDeployments(context.Background(), b.run, "o/r", "m1", false)
		if err != nil || len(d.Deployments) != 1 || d.Deployments[0].State != "cancelled" {
			t.Fatalf("%+v %v %v", d, err, b.calls)
		}
	}
	if b.count("actions/runs/55") != 1 || b.count("deployments/5/statuses") != 1 {
		t.Fatalf("calls %v", b.calls)
	}
}

// V0.deploy-cancelled-not-failed: a later deployment to the environment that
// contains the change decides it: its success is the change's, and once
// it is known nothing more is read for it.
func TestCancelledThenLaterDeploySucceeds(t *testing.T) {
	gc := testClient()
	b := &byArgs{out: map[string]string{
		"repos/o/r/deployments?sha=m1":                     `[{"id": 5, "sha": "m1", "environment": "dev"}]`,
		"deployments/5/statuses":                           `[{"state": "error", "log_url": "https://github.com/o/r/actions/runs/55/job/66"}]`,
		"repos/o/r/actions/runs/55":                        `{"conclusion": "cancelled"}`,
		"repos/o/r/deployments?environment=dev&per_page=1": `[{"id": 9, "sha": "m2", "environment": "dev"}]`,
		"deployments/9/statuses":                           `[{"state": "success", "environment_url": "https://dev.example", "log_url": "https://github.com/o/r/actions/runs/77/job/78"}]`,
		"repos/o/r/compare/m1...m2":                        `{"status": "ahead"}`,
	}}
	for i := 0; i < 3; i++ {
		d, err := gc.fetchDeployments(context.Background(), b.run, "o/r", "m1", false)
		if err != nil || len(d.Deployments) != 1 || d.Deployments[0].State != "success" || d.Deployments[0].URL != "https://dev.example" {
			t.Fatalf("%+v %v %v", d, err, b.calls)
		}
	}
	if n := len(b.calls); n != 6+2 {
		t.Fatalf("%d calls: %v", n, b.calls)
	}
}

// V0.deploy-cancelled-not-failed: a later deployment that does not contain
// the change does not decide it.
func TestCancelledLaterDeployWithoutTheChange(t *testing.T) {
	gc := testClient()
	b := &byArgs{out: map[string]string{
		"repos/o/r/deployments?sha=m1":                     `[{"id": 5, "sha": "m1", "environment": "dev"}]`,
		"deployments/5/statuses":                           `[{"state": "error", "log_url": "https://github.com/o/r/actions/runs/55"}]`,
		"repos/o/r/actions/runs/55":                        `{"conclusion": "cancelled"}`,
		"repos/o/r/deployments?environment=dev&per_page=1": `[{"id": 9, "sha": "r0", "environment": "dev"}]`,
		"deployments/9/statuses":                           `[{"state": "success"}]`,
		"repos/o/r/compare/m1...r0":                        `{"status": "behind"}`,
	}}
	for i := 0; i < 2; i++ {
		d, err := gc.fetchDeployments(context.Background(), b.run, "o/r", "m1", false)
		if err != nil || len(d.Deployments) != 1 || d.Deployments[0].State != "cancelled" {
			t.Fatalf("%+v %v %v", d, err, b.calls)
		}
	}
	if b.count("compare/") != 1 {
		t.Fatalf("calls %v", b.calls)
	}
}

// V0.deploy-cancelled-not-failed: a run that failed stays a failure, and so
// does an error whose log is not an Actions run.
func TestFailedRunStaysAFailure(t *testing.T) {
	gc := testClient()
	b := &byArgs{out: map[string]string{
		"repos/o/r/deployments?sha=m1": `[{"id": 5, "sha": "m1", "environment": "dev"}, {"id": 6, "sha": "m1", "environment": "prod"}]`,
		"deployments/5/statuses":       `[{"state": "error", "log_url": "https://github.com/o/r/actions/runs/55/job/66"}]`,
		"deployments/6/statuses":       `[{"state": "failure", "log_url": "https://ci.example/build/6"}]`,
		"repos/o/r/actions/runs/55":    `{"conclusion": "failure"}`,
	}}
	for i := 0; i < 2; i++ {
		d, err := gc.fetchDeployments(context.Background(), b.run, "o/r", "m1", false)
		if err != nil || len(d.Deployments) != 2 || d.Deployments[0].State != "error" || d.Deployments[1].State != "failure" {
			t.Fatalf("%+v %v %v", d, err, b.calls)
		}
	}
	if len(b.calls) != 2+3+0 {
		t.Fatalf("calls %v", b.calls)
	}
}

// V0.deploy-cancelled-not-failed: a log URL that names only the job (a check
// run) reaches the run through the job.
func TestCancelledRunThroughTheJob(t *testing.T) {
	gc := testClient()
	b := &byArgs{out: map[string]string{
		"repos/o/r/deployments?sha=m1":                     `[{"id": 5, "sha": "m1", "environment": "dev"}]`,
		"deployments/5/statuses":                           `[{"state": "error", "log_url": "https://github.com/o/r/runs/66"}]`,
		"repos/o/r/actions/jobs/66":                        `{"id": 66, "run_id": 55}`,
		"repos/o/r/actions/runs/55":                        `{"conclusion": "cancelled"}`,
		"repos/o/r/deployments?environment=dev&per_page=1": `[{"id": 5, "sha": "m1", "environment": "dev"}]`,
	}}
	d, err := gc.fetchDeployments(context.Background(), b.run, "o/r", "m1", false)
	if err != nil || len(d.Deployments) != 1 || d.Deployments[0].State != "cancelled" {
		t.Fatalf("%+v %v %v", d, err, b.calls)
	}
}

package github

// Which of a PR's checks gate its merge, and in which state.

import (
	"slices"
	"strings"
	"time"
)

// The states CheckState gives a check.
const (
	checkFail    string = "fail"
	checkRunning string = "running"
)

// Counts reports whether a check gates a merge: every
// check does but an advisory one, whose name ends in "(advisory)". A
// self-hosted runner that is asleep keeps such a check queued for hours, and
// GitHub ends no queued job by itself. Every place that decides whether CI
// passed for a merge reads the checks through it: the PR's checks (fromView,
// for the poll, the merge ask and auto-merge), the detail's summary and the
// host's last look before it merges (MergeBlock). The detail still lists an
// advisory check with its state.
func Counts(name string) bool {
	return !strings.HasSuffix(strings.ToLower(strings.TrimSpace(name)), "(advisory)")
}

// gating is the detail's checks that gate a merge (Gating).
func (d Detail) gating() []Check { return Gating(d.Checks) }

// Gating is the checks of one head that gate a merge: every check but an
// advisory one (Counts), a run that a newer run of the same check replaced, one of a fallback pair that the
// other settled (localFallback), and one a passed merge train stands in for (coveredByTrain). Every place that decides whether CI passed
// reads the checks through it: the poll and the merge ask (fromView), the
// detail's summary and the host's last look before it merges (MergeBlock).
func Gating(cs []Check) []Check {
	out := make([]Check, 0, len(cs))
	for i, c := range cs {
		if Counts(c.Name) && !superseded(cs, i) && !localFallback(cs, i) && !coveredByTrain(cs, i) {
			out = append(out, c)
		}
	}
	return out
}

// superseded reports whether cs[i] is a run that a newer run of the same
// check (same name, same workflow) on the head replaced: marking a PR ready,
// editing it, a re-run or a second event starts the workflow again, and
// GitHub keeps the older run in the rollup beside the new one. The newest
// run says what the check is: a failure that a newer run replaced no longer
// fails CI, and while the newer run runs CI waits.
// A newer run that was skipped replaces only a cancelled run: a workflow that
// does its work on one event and skips on the others keeps its real result.
// A cancelled run with no start time is replaced by any run that was not
// cancelled.
func superseded(cs []Check, i int) bool {
	c := cs[i]
	cancelled := strings.EqualFold(c.Conclusion, "CANCELLED")
	for j, o := range cs {
		if j == i || o.Name != c.Name || o.Workflow != c.Workflow {
			continue
		}
		if c.StartedAt != nil && o.StartedAt != nil {
			if o.StartedAt.After(*c.StartedAt) && (cancelled || !strings.EqualFold(o.Conclusion, "SKIPPED")) {
				return true
			}
		} else if cancelled && !strings.EqualFold(o.Conclusion, "CANCELLED") {
			return true
		}
	}
	return false
}

// LocalPrefix names a commit status that stands in for a check of the same
// name (scripts/ci-local.sh posts local/test for the runner's test).
const LocalPrefix = "local/"

// localFallback reports whether cs[i] is one of a pair "X" (the runner's
// check) and "local/X" (the same gate run on a host, a fallback) that does
// not count because the other one settled it:
// the runner's X passed, so local/X does not count, whatever it says (a red
// local gate is load on that host); or local/X passed while X has not
// finished (the runner is down, the job stays queued), or X was cancelled
// (the merge queue, cancels a PR's own run once a merge train
// that holds its head passed and posted local/X), so X does not count.
// A failed X always counts: a red runner check is fixed or re-run there,
// not outvoted by a host.
func localFallback(cs []Check, i int) bool {
	c := cs[i]
	if name, ok := strings.CutPrefix(c.Name, LocalPrefix); ok {
		for _, o := range cs {
			if o.Name == name && o.State == "pass" {
				return true
			}
		}
		return false
	}
	if c.State != checkRunning && !strings.EqualFold(c.Conclusion, "CANCELLED") {
		return false
	}
	for _, o := range cs {
		if o.Name == LocalPrefix+c.Name && o.State == "pass" {
			return true
		}
	}
	return false
}

// GateStatus is the commit status a merge train's gate posts on each head it
// passed (SPEC 8.4).
const GateStatus = LocalPrefix + "test"

// coveredByTrain reports whether cs[i] is a job of a run that a passed merge
// train stands in for (Check.Covered) and that has no result of its own: it
// is still going, or was cancelled, and the train's status on the head is
// green. Whatever the job is called (V0.train-covered-runs). A job that
// failed always counts.
func coveredByTrain(cs []Check, i int) bool {
	c := cs[i]
	if !c.Covered || c.State != checkRunning && !strings.EqualFold(c.Conclusion, "CANCELLED") {
		return false
	}
	return slices.ContainsFunc(cs, func(o Check) bool { return o.Name == GateStatus && o.State == "pass" })
}

// CheckState reads a CheckRun (status, conclusion) or a commit status (state)
// as fail, running, pass or skipped. started and ended are a CheckRun's times
// (zero: none).
func CheckState(typename, status, conclusion, state string, started, ended time.Time) string {
	if typename == "StatusContext" || (status == "" && state != "") {
		switch strings.ToUpper(state) {
		case "SUCCESS":
			return "pass"
		case "PENDING", "EXPECTED":
			return "running"
		default:
			return "fail"
		}
	}
	if !strings.EqualFold(status, "COMPLETED") && !endedStale(status, conclusion, started, ended) {
		return "running"
	}
	switch strings.ToUpper(conclusion) {
	case "SUCCESS":
		return "pass"
	case "NEUTRAL", "SKIPPED", "STALE":
		return "skipped"
	default:
		return "fail"
	}
}

// endedStale reports a check run that finished though GitHub's status still
// says IN_PROGRESS (V0.stale-check-status): GitHub can miss that last update,
// and the record then never changes. It has a conclusion and an end that is
// not before its start; an end before the start is an earlier attempt's. A
// queued check has not started, so a result on it is not its own.
func endedStale(status, conclusion string, started, ended time.Time) bool {
	return strings.EqualFold(status, "IN_PROGRESS") && conclusion != "" &&
		ts(started) != nil && ts(ended) != nil && !ended.Before(started)
}

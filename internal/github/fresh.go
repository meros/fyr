package github

import (
	"regexp"
	"strings"
	"time"
)

// V0.fresh-ci: what a PR's green checks say about the main they tested.

// trainMain is how a merge train's local/test names the main it built on
// (scripts/merge-queue.sh: "passed in merge train <sha> on main <sha> …").
var trainMain = regexp.MustCompile(`\bon main ([0-9a-f]{7,40})\b`)

// ciBase reads, of one head's checks, the main a green local/test from a
// merge train names (base) and when the oldest green gating pull_request
// run was created (at): such a run checks out the merge ref GitHub made
// then, main at that moment, and a re-run keeps it. A local/test that a
// green runner check outvotes (localFallback) still tells its base, so base
// reads all checks.
func ciBase(all, gating []Check) (base string, at *time.Time) {
	for _, c := range all {
		if strings.HasPrefix(c.Name, LocalPrefix) && c.State == "pass" {
			if m := trainMain.FindStringSubmatch(c.Description); m != nil {
				base = m[1]
			}
		}
	}
	for _, c := range gating {
		if c.State != "pass" || c.RunCreatedAt == nil || !strings.EqualFold(c.RunEvent, "pull_request") {
			continue
		}
		if at == nil || c.RunCreatedAt.Before(*at) {
			t := *c.RunCreatedAt
			at = &t
		}
	}
	return base, at
}

package core

import "strings"

// V0.merge-post-intent: every merge ask names what happens after the PR lands
// (settle: true, then: "<stage>", or after: "<short next step>"). AfterOnLand
// stores the agent's short note of concrete follow-up work right after the
// merge, collapsed to one line and bounded like settle_request's why. It
// clears once the change lands, ends, is dismissed, or has neither an alive
// merge ask nor a merge in flight.

const maxAfterOnLand = 200

// cleanAfterOnLand collapses whitespace to one line and truncates to
// maxAfterOnLand bytes.
func cleanAfterOnLand(s string) string {
	return TruncHead(strings.Join(strings.Fields(s), " "), maxAfterOnLand)
}

// dropAfterOnLand clears a change's after-merge note once the change has
// landed, ended, been dismissed, or has no live merge ask or in-flight merge.
func dropAfterOnLand(t *Thread) {
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.AfterOnLand == "" {
			continue
		}
		if c.landed() || c.Phase.Ended() || c.Dismissed || (!c.InMerge() && !mergeAskAlive(t, c)) {
			c.AfterOnLand = ""
		}
	}
}

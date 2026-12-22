package core

import (
	"fmt"
	"slices"
	"time"
)

// V0.merge-settle: an agent whose PR is its last work says so with the merge
// ask (change_request {change, ask: "merge", settle: true}). When the change
// lands, Fyr does what the agent's settle_request would have done then, by
// the project's "Agent says done" as the engine read it at the ask: Settle
// arms "settle when done" as the agent's (V0.203), Ask me shows the Settle
// chip. The merge's success is then no news that needs the agent, so its
// notice waits for the next turn instead of waking it. A merge that does
// not happen (refused, failed, declined, void, closed on red CI or a
// review, its head moved) drops the word, and that notice still wakes.

// SettleOnLand is a change's settle intent: when the agent gave it, its why
// for the chip, and whether the project settled on request at the ask.
type SettleOnLand struct {
	At   time.Time `json:"at"`
	Why  string    `json:"why,omitempty"`
	Auto bool      `json:"auto,omitempty"`
}

// settleOnLandWhy is the chip's why when the agent gave none.
func settleOnLandWhy(c *Change) string {
	if c.PR != nil && c.PR.Number > 0 {
		return fmt.Sprintf("PR #%d merged", c.PR.Number)
	}
	return "PR merged"
}

// mergeAskAlive reports an agent merge ask of c that is held for CI or open
// for the owner.
func mergeAskAlive(t *Thread, c *Change) bool {
	return slices.ContainsFunc(slices.Concat(t.Decisions, t.HeldAsks), func(d Decision) bool {
		if !isMergeAsk(d) {
			return false
		}
		id, _ := d.Effect.Args["change"].(string)
		return id == c.ID
	})
}

// landed reports a change whose PR merged.
func (c *Change) landed() bool {
	return c.Phase.Reached(PhaseLanded) || c.PR.Merged()
}

// settleOnLand applies or drops the settle intents after a reduce: a change
// that landed does what settle_request would; one whose merge is neither
// asked, in flight nor done drops it.
func settleOnLand(t *Thread, now time.Time) []Event {
	var out []Event
	for i := range t.Changes {
		c := &t.Changes[i]
		s := c.SettleOnLand
		switch {
		case s == nil:
			continue
		case c.landed() && !c.Phase.Ended():
			c.SettleOnLand = nil
			if t.ArchivedAt != nil || t.Settle.At != nil {
				continue
			}
			deliver(t, s.Why, &Delivery{Kind: DeliveredMerged, Ref: changeName(c), Proof: string(PhaseLanded)}, s.Auto, "", now)
			out = append(out, Event{"settle.onLand", map[string]any{"change": c.ID, "auto": s.Auto, "why": s.Why}})
		case c.Phase.Ended() || c.Dismissed || (!c.InMerge() && !mergeAskAlive(t, c)):
			c.SettleOnLand = nil
		}
	}
	return out
}

// dropSettleOnLand drops every change's settle intent: the owner's message
// means more work, as it clears the agent's settle_request (V0.merge-settle
// (4), V0.merge-settle-send). Only called for owner messages (from == ""),
// never for another thread's thread_send.
func dropSettleOnLand(t *Thread) {
	for i := range t.Changes {
		t.Changes[i].SettleOnLand = nil
	}
}

// settlesOnLand reports that the merge effect is for a change that carries the
// agent's settle intent, or already landed and consumed it before the effect's
// result arrived (V0.merge-settle-land-race).
func settlesOnLand(t *Thread, ef Effect) bool {
	req := ef.AsRun().Request
	if req == nil || req.Action != FyrMerge {
		return false
	}
	url, _ := req.Args["pr"].(string)
	c := changeByPR(t, url)
	if c == nil {
		return false
	}
	return c.SettleOnLand != nil || (ef.AsMerge().Settle && c.landed() && !c.Phase.Ended())
}

// settleOnStart is a chip's or a Run card's settle: true: an in: "new"
// chip whose press started the thread that has the work
// (V0.offer-new-settle), or a Run card that exited 0 (V0.delivered: ran).
// The thread does what its agent's settle_request would have done, by the
// project's setting read at the offer.
func settleOnStart(t *Thread, a ActionSpec, now time.Time) []Event {
	if t.ArchivedAt != nil || t.Settle.At != nil {
		return nil
	}
	d := &Delivery{Kind: DeliveredHandoff, Ref: a.Label}
	why := "handed off: " + a.Label
	if a.Request {
		d = &Delivery{Kind: DeliveredRan, Ref: a.ID, Proof: "exit 0"}
		why = "ran: " + a.Why
	}
	why = TruncHead(why, 200)
	deliver(t, why, d, a.SettleAuto, "", now)
	return []Event{{"settle.onStart", map[string]any{"action": a.ID, "auto": a.SettleAuto, "why": why, "kind": d.Kind}}}
}

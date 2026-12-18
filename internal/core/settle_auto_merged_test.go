package core

import "testing"

// V0.settle-auto-merged: on a project set to settle, the agent's
// settle_request settles only a thread whose work is merged. A thread with no
// landed change (a question answered, research, a cancel) or with a PR still
// open gets the owner's Settle chip instead.
func TestSettleRequestAutoOnlyForMergedWork(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		changes []Change
		auto    bool
	}{
		"no change":     {nil, false},
		"open PR":       {[]Change{{ID: "c_1", Kind: KindCode, Phase: PhaseReview, PR: &PR{State: PROpen}}}, false},
		"closed PR":     {[]Change{{ID: "c_1", Kind: KindCode, Phase: PhaseAbandoned, PR: &PR{State: PRClosed}}}, false},
		"merged":        {[]Change{{ID: "c_1", Kind: KindCode, Phase: PhaseLanded, PR: &PR{State: PRMerged}}}, true},
		"live":          {[]Change{{ID: "c_1", Kind: KindCode, Phase: PhaseLive, PR: &PR{State: PRMerged}}}, true},
		"merged + open": {[]Change{{ID: "c_1", Kind: KindCode, Phase: PhaseLanded, PR: &PR{State: PRMerged}}, {ID: "c_2", Kind: KindCode, Phase: PhaseReview, PR: &PR{State: PROpen}}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			th, v := &Thread{ID: "t_1", Changes: c.changes}, &View{}
			res := step(t, th, v, Input{Source: FromAgent, Kind: KindSettleRequest, Args: Args{"why": "done", "auto": true}}, ct0)
			if got := res.Reply == SettleAskAuto; got != c.auto {
				t.Fatalf("auto = %v, reply %v", got, res.Reply)
			}
			if !c.auto && (th.SettleAsk == nil || th.SettleAsk.Why != "done") {
				t.Fatalf("no chip: %+v", th.SettleAsk)
			}
		})
	}
}

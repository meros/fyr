package core

import "testing"

// V0.settle-auto-merged, amended by V0.delivered: kind "merged" is the
// merged-work delivery. It settles by itself only when a change landed and
// no PR is open; otherwise the claim is refused and nothing changes. Other
// kinds settle by themselves too (delivery_test.go).
func TestMergedDeliveryNeedsLandedWork(t *testing.T) {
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
			in := Input{Source: FromAgent, Kind: KindSettleRequest, Args: Args{"why": "done", "kind": "merged", "auto": true}}
			nt, _, res, err := Reduce(th, v, in, ct0)
			if !c.auto {
				if err == nil {
					t.Fatalf("a merged claim without landed work was taken: %+v", nt.SettleAsk)
				}
				return
			}
			if err != nil || res.Reply != SettleAskAuto || nt.Settle.At == nil {
				t.Fatalf("err %v reply %v settle %+v", err, res.Reply, nt.Settle)
			}
		})
	}
}

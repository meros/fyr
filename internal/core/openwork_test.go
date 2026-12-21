package core

import (
	"strings"
	"testing"
)

// V0.open-work (decision 0053): core asks one question, "is anything open?",
// and each adapter (the forge's PRs, git's branches) answers for its part.

// openThread has a landed main PR (c_1), an open PR (c_2) and a pushed
// branch with no PR that git has not seen land (c_3).
func openThread() *Thread {
	return &Thread{ID: "t_1",
		Changes: []Change{
			{ID: "c_1", Kind: KindCode, Title: "fix", Phase: PhaseLanded, PR: &PR{State: PRMerged, Number: 12}},
			{ID: "c_2", Kind: KindCode, Title: "more", Phase: PhaseReview, PR: &PR{State: PROpen, Number: 13}},
			{ID: "c_3", Kind: KindCode, Title: "side", Branch: "side-x", Phase: PhaseWorking, Observed: "rec_1"},
		},
		Refs: []Ref{{ID: "rec_1", Branch: "side-x"}},
	}
}

func TestOpenWorkAsksEveryAdapter(t *testing.T) {
	t.Parallel()
	th := openThread()
	got := OpenWork(th)
	if len(got) != 2 || got[0] != (OpenItem{SourceForge, "c_2", "PR #13 is open"}) ||
		got[1] != (OpenItem{SourceGit, "c_3", "branch side-x has not landed"}) {
		t.Fatalf("open work %+v", got)
	}
	if NothingOpen(th) {
		t.Fatal("nothing open with a PR and a branch open")
	}
	th.Changes[1].PR.State = PRMerged
	if NothingOpen(th) {
		t.Fatal("the branch is still open")
	}
	th.Refs[0].Ended = true
	if !NothingOpen(th) || len(OpenWork(th)) != 0 {
		t.Fatalf("open work %+v", OpenWork(th))
	}
}

// Settle when merged waits for every open item, a branch too, as workDone
// does; a Rule stored under the old name noOpenPR reads the same.
func TestSettleWhenMergedWaitsForAllOpenWork(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{WhenNothingOpen, whenNoOpenPR} {
		th := openThread()
		th.Changes[1].PR.State = PRMerged
		w := When{Kind: kind}
		if w.eval(th, nil, ct0) != no {
			t.Fatalf("%s holds while branch side-x is open", kind)
		}
		th.Changes[2].Dismissed = true
		if w.eval(th, nil, ct0) != yes {
			t.Fatalf("%s does not hold with nothing open", kind)
		}
	}
}

func TestMergedDeliveryNamesWhatIsOpen(t *testing.T) {
	t.Parallel()
	th := openThread()
	th.Changes[1].PR.State = PRMerged
	_, _, _, err := Reduce(th, &View{}, deliverReq(DeliveredMerged, "", "", true), ct0)
	if err == nil || !strings.Contains(err.Error(), "branch side-x has not landed") {
		t.Fatalf("err %v", err)
	}
	if th.SettleAsk != nil || th.Settle.At != nil {
		t.Fatal("a refused claim changed the thread")
	}
}

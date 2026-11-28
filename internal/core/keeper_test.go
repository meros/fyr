package core

import (
	"strings"
	"testing"
	"time"
)

func keeperEffects(res Result) []Effect {
	var out []Effect
	for _, e := range res.Effects {
		if e.Kind == EffectKeeper {
			out = append(out, e)
		}
	}
	return out
}

func keeperThread() *Thread {
	return &Thread{ID: "t_k", Title: "Matcher", CreatedAt: ct0, Changes: []Change{{ID: "c_a", Key: "a", Kind: KindCode, Title: "Sources and matcher", Phase: PhaseReview,
		PR: &PR{URL: "https://github.com/acme/app/pull/12", Repo: "acme/app", Number: 12, State: "OPEN", Checks: ChecksPass, ChecksTotal: 14, ChecksDone: 14}}}}
}

// V0.keeper-return-cards (1): a run that ends with the work done asks for a
// return card once; the card lands Fyr's facts from templates and the
// model's words as inferred lines, with only the evidence that is real.
func TestKeeperCardOnReturn(t *testing.T) {
	th, v := keeperThread(), &View{}
	fx := keeperEffects(runEnded(t, th, v))
	if len(fx) != 1 || fx[0].Text != "done" || fx[0].Run != 1 {
		t.Fatalf("effects %+v", fx)
	}
	// The same return at the next reduce asks nothing more.
	if fx := keeperEffects(step(t, th, v, Input{Source: Observer(ObsClock), Kind: KindClock}, ct0.Add(time.Minute))); len(fx) != 0 {
		t.Fatalf("asked again: %+v", fx)
	}
	words := KeeperWords{
		Why:      []KeeperLine{{Text: "You asked for the matcher."}},
		Did:      []KeeperLine{{Text: "  Dropped fuzzy matching. ", Refs: []KeeperRef{{Label: "#12"}, {Label: "matcher/score.ts:40"}, {Label: "../etc/passwd:1"}, {Label: "#99"}}}},
		Look:     &KeeperLine{Text: "The 0.82 threshold.", Refs: []KeeperRef{{Label: "matcher/score.ts:40"}}},
		Decision: "I suggest opening the PR and merging it.",
	}
	res := step(t, th, v, Input{Source: Observer(ObsKeeper), Kind: KindKeeperMade, Thread: th.ID, Args: KeeperMade{For: "done", Run: 1, Words: words}}, ct0)
	k := th.Keeper
	if k == nil || len(res.Events) == 0 {
		t.Fatalf("no card: %+v", res)
	}
	if k.Did[0].Kind != LineFact || k.Did[0].Text != "#12: 14 of 14 checks green." || k.Did[0].Refs[0].URL == "" {
		t.Fatalf("fact %+v", k.Did[0])
	}
	d := k.Did[1]
	if d.Kind != LineInferred || d.Text != "Dropped fuzzy matching." || len(d.Refs) != 2 || d.Refs[0].Kind != "pr" || d.Refs[1].Kind != "diff" || d.Refs[1].Line != 40 {
		t.Fatalf("inferred %+v", d)
	}
	if k.Why[0].Kind != LineInferred || k.Look == nil || k.Look.Refs[0].Path != "matcher/score.ts" {
		t.Fatalf("why/look %+v %+v", k.Why, k.Look)
	}
	if k.Decision == nil || k.Decision.Action != "pr" || k.Decision.Kind != LineInferred || !strings.HasPrefix(k.Decision.Text, "I suggest") || k.Decision.URL == "" {
		t.Fatalf("decision %+v", k.Decision)
	}
	// A new run leaves the card stale; the next return asks again.
	th.Running = true
	step(t, th, v, Input{Source: Observer(ObsClock), Kind: KindClock}, ct0)
	if !th.Keeper.Stale {
		t.Fatal("the card did not go stale")
	}
	if fx := keeperEffects(step(t, th, v, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{}}, ct0)); len(fx) != 1 || fx[0].Run != 2 {
		t.Fatalf("second return %+v", fx)
	}
	// A result for the return the thread has left lands nothing.
	old := th.Keeper
	step(t, th, v, Input{Source: Observer(ObsKeeper), Kind: KindKeeperMade, Thread: th.ID, Args: KeeperMade{For: "done", Run: 1}}, ct0)
	if th.Keeper != old && th.Keeper.Run == 1 && !th.Keeper.Stale {
		t.Fatalf("an old result landed: %+v", th.Keeper)
	}
}

// V0.keeper-return-cards (1): a question has its own card, so it asks for
// no return card; a failure does, wired to Retry, with Fyr's template line
// when the model writes nothing.
func TestKeeperCardSkipsQuestions(t *testing.T) {
	th, v := keeperThread(), &View{}
	th.Decisions = []Decision{{ID: "d_1", Kind: DecisionAsk, Questions: []Question{{Question: "Which?"}}, CreatedAt: ct0}}
	if fx := keeperEffects(runEnded(t, th, v)); len(fx) != 0 {
		t.Fatalf("a question asked for a card: %+v", fx)
	}
	th, v = keeperThread(), &View{}
	th.Running = true
	res := step(t, th, v, Input{Source: Observer(ObsProcess), Kind: KindRunEnded, Args: RunEndedArgs{Failure: &Failure{Class: "api", Message: "API error 500", At: ct0}}}, ct0)
	fx := keeperEffects(res)
	if len(fx) != 1 || !strings.HasPrefix(fx[0].Text, ClaimFailure) {
		t.Fatalf("failure: %+v (sig %q)", fx, ReturnSig(th, ct0))
	}
	step(t, th, v, Input{Source: Observer(ObsKeeper), Kind: KindKeeperMade, Thread: th.ID, Args: KeeperMade{For: fx[0].Text, Run: fx[0].Run, Error: "no login"}}, ct0)
	k := th.Keeper
	if k == nil || k.Decision.Action != "retry" || k.Decision.Kind != LineFact || k.Error != "no login" {
		t.Fatalf("card %+v", k)
	}
	if !strings.Contains(k.Did[len(k.Did)-1].Text, "The run failed: API error 500") {
		t.Fatalf("did %+v", k.Did)
	}
}

// A merge the agent asked for wires the decision to that ask.
func TestKeeperDecisionMergeAsk(t *testing.T) {
	th := keeperThread()
	th.RunEnds = 1
	th.Decisions = []Decision{{ID: "d_m", Kind: DecisionEffect, Effect: &EffectReq{Action: FyrMerge, Args: map[string]any{"change": "c_a"}}, CreatedAt: ct0}}
	d := KeeperSuggest(th, ct0)
	if d.Action != "decision" || d.Decision != "d_m" || d.Label != "Merge #12" {
		t.Fatalf("%+v", d)
	}
	if ReturnSig(th, ct0) != "ask:d_m" {
		t.Fatalf("sig %q", ReturnSig(th, ct0))
	}
}

// The owner's dismiss hides the card until the next return.
func TestKeeperDismiss(t *testing.T) {
	th := keeperThread()
	th.Keeper = &KeeperCard{For: "done"}
	if _, err := Registry[KindKeeperDismiss].Apply(th, &View{}, nil, ct0); err != nil || !th.Keeper.Dismissed {
		t.Fatalf("%v %+v", err, th.Keeper)
	}
	if r := Registry[KindKeeperDismiss].Available(th, &View{}, ct0); r == "" {
		t.Fatal("dismiss twice")
	}
}

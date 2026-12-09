package core

import (
	"strings"
	"testing"
	"time"
)

// V0.agent-plan: the agent's list of steps is kept whole, bounded, and
// cleared by an empty list and by settling.
func TestPlanKeptAndCleared(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t"}
	steps := []PlanStep{{Text: "Read the code", Status: "done"}, {Text: " Write it ", Status: "active"}, {Text: "  ", Status: "pending"}, {Text: "Test", Status: "weird"}}
	th = dstep(t, th, Observer(ObsProcess), KindPlan, PlanArgs{Steps: steps}, now)
	want := []PlanStep{{"Read the code", "done"}, {"Write it", "active"}, {"Test", "pending"}}
	if len(th.Plan) != len(want) {
		t.Fatalf("plan %+v", th.Plan)
	}
	for i := range want {
		if th.Plan[i] != want[i] {
			t.Fatalf("step %d: %+v, want %+v", i, th.Plan[i], want[i])
		}
	}

	var many []PlanStep
	for range 80 {
		many = append(many, PlanStep{Text: strings.Repeat("x", 500), Status: "pending"})
	}
	th = dstep(t, th, Observer(ObsProcess), KindPlan, PlanArgs{Steps: many}, now)
	if len(th.Plan) != planMaxSteps || len(th.Plan[0].Text) > planMaxText {
		t.Fatalf("not bounded: %d steps, %d bytes", len(th.Plan), len(th.Plan[0].Text))
	}

	th = dstep(t, th, Observer(ObsProcess), KindPlan, PlanArgs{}, now)
	if th.Plan != nil {
		t.Fatalf("an empty list kept %+v", th.Plan)
	}

	th = dstep(t, th, Observer(ObsProcess), KindPlan, PlanArgs{Steps: steps[:1]}, now)
	settleNow(th, now)
	if th.Plan != nil {
		t.Fatal("settling kept the plan")
	}
}

func TestPlanOnlyObserved(t *testing.T) {
	t.Parallel()
	if _, _, _, err := Reduce(&Thread{ID: "t"}, nil, Input{Source: FromAgent, Kind: KindPlan, Thread: "t", Args: PlanArgs{}}, time.Now()); err == nil {
		t.Fatal("the agent's tool set the plan")
	}
}

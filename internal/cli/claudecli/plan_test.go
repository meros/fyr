package claudecli

import (
	"reflect"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// V0.agent-plan: a main-agent TodoWrite is also a Plan; a subagent's is not.
func TestTodoWritePlan(t *testing.T) {
	t.Parallel()
	in := `{"type":"assistant","parent_tool_use_id":null,"message":{"role":"assistant","content":[
	 {"type":"tool_use","id":"t1","name":"TodoWrite","input":{"todos":[
	  {"content":"Read the code","activeForm":"Reading the code","status":"completed"},
	  {"content":"Write the fix","activeForm":"Writing the fix","status":"in_progress"},
	  {"content":"","status":"pending"},
	  {"content":"Run the tests","activeForm":"Running the tests","status":"pending"}]}}]}}`
	evs := Translate(decode(t, in))
	var got []cli.Plan
	for _, e := range evs {
		if p, ok := e.(cli.Plan); ok {
			got = append(got, p)
		}
	}
	want := []cli.Plan{{Steps: []cli.PlanStep{
		{Text: "Read the code", Status: cli.StepDone},
		{Text: "Writing the fix", Status: cli.StepActive},
		{Text: "Run the tests", Status: cli.StepPending},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}

	sub := `{"type":"assistant","parent_tool_use_id":"a1","message":{"role":"assistant","content":[
	 {"type":"tool_use","id":"t2","name":"TodoWrite","input":{"todos":[{"content":"x","status":"pending"}]}}]}}`
	for _, e := range Translate(decode(t, sub)) {
		if _, ok := e.(cli.Plan); ok {
			t.Fatal("a subagent's to-do list became the thread's plan")
		}
	}

	empty := `{"type":"assistant","parent_tool_use_id":null,"message":{"role":"assistant","content":[
	 {"type":"tool_use","id":"t3","name":"TodoWrite","input":{"todos":[]}}]}}`
	n := 0
	for _, e := range Translate(decode(t, empty)) {
		if p, ok := e.(cli.Plan); ok {
			n++
			if len(p.Steps) != 0 {
				t.Fatalf("empty list: %+v", p)
			}
		}
	}
	if n != 1 {
		t.Fatal("an empty to-do list did not clear the plan")
	}
}

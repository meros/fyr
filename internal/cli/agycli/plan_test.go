package agycli

import (
	"reflect"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// V0.agent-plan: an ACP plan update is Fyr's Plan.
func TestACPPlan(t *testing.T) {
	t.Parallel()
	upd := map[string]any{"sessionUpdate": "plan", "entries": []any{
		map[string]any{"content": "Survey", "priority": "high", "status": "completed"},
		map[string]any{"content": "Build", "priority": "medium", "status": "in_progress"},
		map[string]any{"content": " ", "status": "pending"},
		map[string]any{"content": "Ship", "priority": "low", "status": "pending"},
	}}
	want := cli.Plan{Steps: []cli.PlanStep{{Text: "Survey", Status: cli.StepDone}, {Text: "Build", Status: cli.StepActive}, {Text: "Ship", Status: cli.StepPending}}}
	if got := acpPlan(upd); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

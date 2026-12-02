package engine

import (
	"strings"
	"testing"
)

// V0.decline-reason: the agent is told not to ask why after a merge decline.
func TestChangeRequestDescSaysNotToAskWhyAfterDecline(t *testing.T) {
	if !strings.Contains(ChangeRequestDesc, "never post a card or ask after a decline to ask why") {
		t.Fatalf("change_request's description does not say it: %q", ChangeRequestDesc)
	}
}

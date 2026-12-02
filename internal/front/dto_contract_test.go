package front

import (
	"testing"

	"github.com/meros/fyr/internal/testkit/dtofixture"
)

// V0.dto-contract-fixtures: the front's endpoints that Settings reads write
// their fixture, as the host's do (internal/server/dto_contract_test.go).
func TestFrontDTOContractFixtures(t *testing.T) {
	t.Parallel()
	dtofixture.Write(t, "authState", dtofixture.Full[AuthState](), AuthState{})
	dtofixture.Write(t, "peerState", dtofixture.Full[PeerState](), PeerState{})
}

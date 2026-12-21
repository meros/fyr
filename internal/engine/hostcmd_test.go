package engine

import (
	"slices"
	"testing"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

// Every declared host command is the owner's alone, on the host record, and
// its reply waits for its run; every Await kind on the host record is either
// declared or the auto-merge setting, which still runs as an effect.
func TestEveryHostCommandIsDeclaredOnce(t *testing.T) {
	for name := range hostCmds {
		k := core.Kinds[name]
		if k == nil || k.On != core.RecHost || !k.Await || !slices.Equal(k.From, []string{core.ByOwner}) {
			t.Errorf("%s: not an owner-only host command: %+v", name, k)
		}
	}
	for name, k := range core.Kinds {
		if k.On == core.RecHost && k.Await && hostCmds[name] == nil && name != core.KindAutoMergeSet {
			t.Errorf("%s waits on the host but is not declared with hostCommand", name)
		}
	}
	for _, name := range append(slices.Clone(hostkinds.ProviderKinds), hostkinds.KindThreadsHandover, hostkinds.KindHostSetupRun) {
		if core.Kinds[name] == nil {
			t.Errorf("%s is not registered", name)
		}
	}
}

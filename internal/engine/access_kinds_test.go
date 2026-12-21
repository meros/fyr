package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

// V0.access-classes (decision 0042 rule 2): every kind an owner can send has a
// class in the one table, and the table names no kind that is gone. This
// package sees every kind there is: core's, and the host commands it declares.
func TestEveryOwnerKindHasAClass(t *testing.T) {
	table := access.Kinds()
	for name, k := range core.Kinds {
		if !slices.Contains(k.From, core.ByOwner) || name == coretest.KindPatch { // coretest's kind, in tests only
			continue
		}
		if _, ok := table[name]; !ok {
			t.Errorf("the owner's kind %q has no class in internal/access: add it as read, view or write", name)
		}
	}
	for name, c := range table {
		if strings.HasPrefix(name, "front.") { // the front's own commands: its test walks them
			continue
		}
		k := core.Kinds[name]
		if k == nil || !slices.Contains(k.From, core.ByOwner) {
			t.Errorf("internal/access names %q, which is not a kind the owner can send", name)
		}
		if c != access.Read && c != access.View && c != access.Write && c != access.Trust {
			t.Errorf("%q: %q is not read, view or write", name, c)
		}
	}
}

// The parts of undeclared work that take turns (decision 0032 slice 2), as the
// guard reads them; internal/guard decides the turns.

package engine

import "github.com/meros/fyr/internal/guard/resource"

// workUnits are the parts of thread's undeclared work, in a stable order.
func (g *Guard) workUnits(thread string) []resource.WorkUnit {
	if g.UndeclaredUnits == nil || g.UndeclaredRotate == nil {
		return nil
	}
	return g.UndeclaredUnits(thread)
}

// majorFaults is what thread has read back so far, in bytes.
func (g *Guard) majorFaults(thread string) uint64 {
	if g.UndeclaredFaults == nil {
		return 0
	}
	return g.UndeclaredFaults(thread)
}

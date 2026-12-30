// The parts of undeclared work that take turns (decision 0032 slice 2), as the
// guard reads them; internal/guard decides the turns.

package engine

import "github.com/meros/fyr/internal/guard/resource"

// workUnits are the parts of thread's undeclared work, in a stable order.
func (g *Guard) workUnits(thread string) []resource.WorkUnit {
	if g.Mech == nil {
		return nil
	}
	return g.Mech.Units(thread)
}

// majorFaults is what thread has read back so far, in bytes.
func (g *Guard) majorFaults(thread string) uint64 {
	if g.Mech == nil {
		return 0
	}
	return g.Mech.Faults(thread)
}

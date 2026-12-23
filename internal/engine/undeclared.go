// Undeclared heavy work: the flags the guard reads.

package engine

import "github.com/meros/fyr/internal/guard/resource"

// flags are the threads that run undeclared heavy work now.
func (g *Guard) flags() []resource.Undeclared {
	if g.Undeclared == nil {
		return nil
	}
	return g.Undeclared()
}

// HasUndeclared says thread runs heavy work Fyr did not admit now
// (V0.freeze-controller): a repeat of its command is a class (heavy.Calls).
func (g *Guard) HasUndeclared(thread string) bool {
	for _, f := range g.flags() {
		if f.Thread == thread {
			return true
		}
	}
	return false
}

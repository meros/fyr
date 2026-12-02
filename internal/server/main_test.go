package server

import (
	"os"
	"testing"

	"github.com/meros/fyr/internal/engine"
)

// TestMain checks every engine apply survives a store and a load, as the
// engine's own tests do (V0.engine-boundaries).
func TestMain(m *testing.M) {
	engine.SerialCheckEveryApply = true
	os.Exit(m.Run())
}

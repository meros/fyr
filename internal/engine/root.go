package engine

import "github.com/meros/fyr/internal/engine/rootrun"

// Re-export rootrun types, states, and errors on package engine so callers
// (server, fyrd, tests) keep the same API.
type (
	RootChallenge = rootrun.Challenge
	RootInfo      = rootrun.Info
	RootAsk       = rootrun.Ask
)

const (
	RootAsking   = rootrun.Asking
	RootAdded    = rootrun.Added
	RootNotAdded = rootrun.NotAdded
)

var (
	ErrNoRootHelper = rootrun.ErrNoHelper
	ErrRootOffer    = rootrun.ErrOffer
)

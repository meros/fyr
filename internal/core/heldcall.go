package core

// HoldEnded is why a held call's wait ended before its admission: Why for the
// agent, and Drop when the thread leaves the queue too (V0.heavy-hold-in-call).
// The agent manager ends the wait with it and the engine reads it, so it
// lives here (V0.engine-boundaries).
type HoldEnded struct {
	Why  string
	Drop bool
}

func (h HoldEnded) Error() string { return h.Why }

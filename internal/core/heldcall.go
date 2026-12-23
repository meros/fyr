package core

// HoldEnded is why a held call's wait ended before its admission: Why for the
// agent, and Drop when the thread leaves the queue too.
// The agent manager ends the wait with it and the engine reads it, so it
// lives here.
type HoldEnded struct {
	Why  string
	Drop bool
}

func (h HoldEnded) Error() string { return h.Why }

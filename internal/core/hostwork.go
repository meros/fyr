package core

// HostWork is one piece of work Fyr runs itself, not an agent: a restart of
// Fyr would end it or lose sight of it, so an update waits for it
// (V0.update-waits-for-work).
type HostWork struct {
	// Kind is command, merge, effect or train.
	Kind string `json:"kind"`
	// Thread asked for it; "" for a train.
	Thread string `json:"thread,omitempty"`
	// What names it in the owner's words: a Run card's why, a train's PRs.
	What string `json:"what,omitempty"`
	// Survives: it goes on over a restart, and its result still arrives.
	Survives bool `json:"survives,omitempty"`
}

// The kinds of HostWork.
const (
	WorkCommand = "command"
	WorkMerge   = "merge"
	WorkEffect  = "action"
	WorkTrain   = "train"
)

// EndedUnseenText ends the output of a command that went on while Fyr
// restarted and was gone, with no exit code, when Fyr came back.
const EndedUnseenText = "The command stopped while Fyr was restarting and left no exit code, so Fyr does not know whether it finished; it was not run again. Check its outcome before you retry."

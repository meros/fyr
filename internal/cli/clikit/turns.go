package clikit

import "github.com/meros/fyr/internal/cli"

// TurnOwner says who began the turn a session runs.
type TurnOwner uint8

const (
	// NoTurn: the session is idle.
	NoTurn TurnOwner = iota
	// Prompted: a prompt Fyr sent began the turn (or a steer took over a
	// turn the CLI began), and that prompt's answer ends it.
	Prompted
	// SelfStarted: the CLI began the turn by itself (an extension's message,
	// a reactive wakeup).
	SelfStarted
	// Reattached: a prompt sent before fyrd restarted began the turn.
	Reattached
)

// Route is where a user message goes.
type Route uint8

const (
	// RouteStart: the session is idle and nothing waits: the message begins
	// a turn.
	RouteStart Route = iota
	// RouteQueue: a turn runs or messages wait: the message waits in Fyr's
	// queue.
	RouteQueue
	// RouteSteer: the message goes to the running turn now, as a steer.
	RouteSteer
)

// Turns is the turn driver of an adapter whose CLI has no message queue of
// its own (agycli, picli): it gives such a CLI Claude Code's queue. It keeps
// who runs the turn, the messages the turn took, the steers the agent has
// not read yet and Fyr's queue, and decides where a message goes. The
// adapter does the I/O (prompt, steer, result) and holds its own mutex
// around every call, so the driver's state stays atomic with the adapter's
// own turn state.
type Turns struct {
	queue    turnQueue
	owner    TurnOwner
	commands []string // the messages the turn took
	accepted []string // steers the agent has not read yet
}

// Reattach restores a session adopted after a restart: a turn that ran
// (began by the CLI itself when selfStarted) and the messages that waited.
func (t *Turns) Reattach(running, selfStarted bool, queued []cli.QueuedMessage) {
	t.owner = NoTurn
	if running {
		t.owner = Reattached
		if selfStarted {
			t.owner = SelfStarted
		}
	}
	t.queue.Load(queued)
}

// Owner is who began the running turn, NoTurn when idle.
func (t *Turns) Owner() TurnOwner { return t.owner }

// Prompted: a turn Fyr prompted runs.
func (t *Turns) Prompted() bool { return t.owner == Prompted }

// Active: a turn runs, whoever began it.
func (t *Turns) Active() bool { return t.owner != NoTurn }

// Busy: a turn runs or messages wait in the queue; a new message waits.
func (t *Turns) Busy() bool { return t.Active() || t.queue.Len() > 0 }

// Queued is the number of messages in Fyr's queue.
func (t *Turns) Queued() int { return t.queue.Len() }

// Route says where a message goes. canSteer is the adapter's own condition
// (the CLI steers, the session has an id). A message steers only a running
// turn, never past a queued message (order), and never as a /command, which
// the CLI runs as a turn of its own.
func (t *Turns) Route(content []cli.Msg, canSteer bool) Route {
	if canSteer && t.Active() && t.queue.Len() == 0 && !IsSlashCommand(content) {
		return RouteSteer
	}
	if t.Busy() {
		return RouteQueue
	}
	return RouteStart
}

// Steer records a steer of the running turn: the turn took the message and
// the agent has yet to read it. A turn the CLI began (or one begun before a
// restart) becomes Fyr's, so the steer's answer ends it: adopted is true
// then.
func (t *Turns) Steer(id string) (adopted bool) {
	if t.owner != Prompted {
		t.owner = Prompted
		adopted = true
	}
	if id != "" {
		t.commands = append(t.commands, id)
		t.accepted = append(t.accepted, id)
	}
	return adopted
}

// Unsteer takes back a steer the CLI refused.
func (t *Turns) Unsteer(id string) {
	t.commands = remove(t.commands, id)
	t.accepted = remove(t.accepted, id)
}

// Begin begins a turn Fyr prompts with message id ("" for none).
func (t *Turns) Begin(id string) {
	t.owner = Prompted
	t.commands = nil
	if id != "" {
		t.commands = []string{id}
	}
	t.accepted = nil
}

// SelfStart: the CLI began a turn by itself. True when it began one; false
// when a turn already ran.
func (t *Turns) SelfStart() bool {
	if t.owner != NoTurn {
		return false
	}
	t.owner = SelfStarted
	t.commands, t.accepted = nil, nil
	return true
}

// End ends the turn and returns the messages it took, which it completes.
func (t *Turns) End() (commands []string) {
	commands = t.commands
	t.owner = NoTurn
	t.commands, t.accepted = nil, nil
	return commands
}

// Release ends the turn only when o began it.
func (t *Turns) Release(o TurnOwner) {
	if t.owner == o {
		t.owner = NoTurn
	}
}

// Accepted: steers wait to be read.
func (t *Turns) Accepted() bool { return len(t.accepted) > 0 }

// TakeAccepted returns every steer not yet read: the agent read them all.
func (t *Turns) TakeAccepted() []string {
	ids := t.accepted
	t.accepted = nil
	return ids
}

// ReadSteer returns the oldest steer not yet read ("" for none): the agent
// read it.
func (t *Turns) ReadSteer() string {
	if len(t.accepted) == 0 {
		return ""
	}
	id := t.accepted[0]
	t.accepted = t.accepted[1:]
	return id
}

// Enqueue puts a message at the back of Fyr's queue.
func (t *Turns) Enqueue(m cli.QueuedMessage) { t.queue.Push(m) }

// Requeue puts a message back at the front of the queue (a steer the CLI
// refused because the run ended meanwhile).
func (t *Turns) Requeue(m cli.QueuedMessage) { t.queue.PushFront(m) }

// Next takes the queue's first message to begin a turn with; false while a
// turn runs or nothing waits.
func (t *Turns) Next() (cli.QueuedMessage, bool) {
	if t.Active() {
		return cli.QueuedMessage{}, false
	}
	return t.queue.Pop()
}

// Cancel takes a message back out of the queue; false when it is not there.
func (t *Turns) Cancel(id string) bool { return t.queue.Cancel(id) }

// Drain empties the queue (the process ended).
func (t *Turns) Drain() []cli.QueuedMessage { return t.queue.Drain() }

func remove(xs []string, x string) []string {
	out := xs[:0:0]
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

package core

// Owner commands (decision 0020): OwnerCommand, the OwnerCommands registry
// and register. Each feature registers its own commands in its own file
// (send.go, run.go, settlecmds.go, inbox.go, ...).

import (
	"errors"
	"maps"
	"sort"
	"time"
)

// Args are the arguments of one command, as decoded from JSON.
type Args map[string]any

// The arguments the command's reduce sets for Apply, over anything the
// client sent: the sender's principal and the Input's actor.
const (
	ArgSentBy = "core.sentBy"
	ArgActor  = "core.actor"
)

func (a Args) Str(k string) string { s, _ := a[k].(string); return s }

// OwnerCommand is one entry in the registry. Every surface (keys, buttons,
// palette, bulk selection) calls OwnerCommands through one command path.
type OwnerCommand struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
	Bulk  bool   `json:"bulk,omitempty"`
	// Available returns "" when the action can run, else the reason it cannot.
	Available func(t *Thread, v *View, now time.Time) string `json:"-"`
	// Apply changes t and v in place and returns what happened: the events
	// to log (an answer, a kept message) and the effects to run. The
	// command's reduce puts its "command" event first.
	Apply func(t *Thread, v *View, a Args, now time.Time) (Result, error) `json:"-"`
	// Agent: another thread's agent may send it too (thread_send,
	// thread_new), as an agent-source Input that names its thread in from.
	Agent bool `json:"-"`
	// Fields are the fields an argument writes, checked against Rights for
	// the sender (5.2).
	Fields map[string]Field `json:"-"`
}

var ErrBadArgs = errors.New("bad arguments")

func always(*Thread, *View, time.Time) string { return "" }

func notArchived(t *Thread, _ *View, _ time.Time) string {
	if t.ArchivedAt != nil {
		return "The thread is archived"
	}
	return ""
}

// OwnerCommands is the one list of owner commands.
var OwnerCommands = map[string]*OwnerCommand{}

// Ordered lists the registry in a stable order for clients.
func Ordered() []*OwnerCommand {
	out := make([]*OwnerCommand, 0, len(OwnerCommands))
	for _, a := range OwnerCommands {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// register adds an owner command: to OwnerCommands (the list clients show)
// and as an Input kind the owner sends (decision 0020); an Agent command
// also from another thread's agent. Each argument in Fields is checked
// against Rights for the sender, and a sender that may not write the
// owner's seenAt leaves it as it was.
func register(a *OwnerCommand) {
	if a.Available == nil {
		a.Available = always
	}
	OwnerCommands[a.Name] = a
	from := ownerOnly
	if a.Agent {
		from = []string{ByOwner, ByAgent}
	}
	RegisterKind(&InputKind{Name: a.Name, From: from, Available: a.Available, Touch: true,
		Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			by := in.Source.Principal()
			args := maps.Clone(mapArgs(in))
			if args == nil {
				args = Args{}
			}
			for k, f := range a.Fields {
				if _, set := args[k]; set {
					if err := CanWrite(f, by, "", "this thread"); err != nil {
						return Result{}, err
					}
				}
			}
			// Another thread's agent: the sending thread is the Input's, never
			// an argument; a thread it starts is its child.
			if by == ByAgent {
				args["from"], args["parent"] = in.From, in.From
			}
			// Who sent it, for an Apply that reads the sender (thread.send's
			// asker): set here, never taken from the client.
			args[ArgSentBy], args[ArgActor] = by, in.Actor
			if r.T.Profile == "" {
				r.T.Profile = r.DefaultProfile // before Apply, so a send reads the thread's account
			}
			seen := r.V.SeenAt
			out, err := a.Apply(r.T, r.V, args, now)
			if err != nil {
				return Result{}, err
			}
			if CanWrite(FieldViewSeen, by, "", "") != nil {
				r.V.SeenAt = seen
			}
			if r.T.Profile == "" {
				r.T.Profile = r.DefaultProfile // a command may have cleared it
			}
			ev := withActor(map[string]any{"action": a.Name, "commandId": in.CmdID}, in)
			if by != ByOwner {
				ev["by"], ev["from"] = by, in.From
			}
			res := Result{Events: append([]Event{{"command", ev}}, out.Events...), Effects: out.Effects}
			return res, nil
		}})
}

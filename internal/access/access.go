// Package access says what each call can change (decision 0042 rule 2,
// V0.access-classes): every command an owner can send and every route of the
// front and of the host has a class, read, view, write or trust.
//
// A command's class is in the table of kinds (table.go), which the front and
// the host import both, so a front and the host it drives decide alike. A
// route's class is written where the route is registered: the host and the
// front register on a Mux, Handle(pattern, class, handler). routes.golden in
// this folder lists every route of both and its class, generated from the
// real muxes; it is the one file a security review reads, and a test fails
// when it and the muxes differ.
//
// A command or a route without a class is write: whoever adds one and
// forgets it is refused, not let through. The HTTP method decides nothing: a
// POST can be a read (a stat of files), and one POST /api/command carries
// both thread.markSeen and pr.merge.
package access

// Class is what a call can change.
type Class string

const (
	// Read changes nothing.
	Read Class = "read"
	// View changes only the owner's view or this client's own record: a read
	// mark, a snooze, a pin, presence, this device's push subscription.
	View Class = "view"
	// Write is anything an agent, a repo, a provider, a project or another
	// device can notice.
	Write Class = "write"
	// Trust is a write that changes who is trusted: adding, approving or
	// signing out a device, pairing or removing an install, a read-only
	// switch, a client's unlock. A read-only client is refused it even inside
	// its unlocked 5 minutes (decision 0042 rule 5, V0.passkey-unlock).
	Trust Class = "trust"
)

// The two classes a route can have that are not its own: they name where its
// class is read from.
const (
	// ByKind: the route carries a command, whose kind has the class.
	ByKind Class = "kind"
	// ByHost: the front's route carries a host's route, which has the class.
	ByHost Class = "host"
)

// Allows says whether a call of class c may be served to a caller who may
// only read and change their own view (a locked client, an install that
// does not drive this host).
func (c Class) Allows() bool { return c == Read || c == View }

// AllowsUnlocked says whether a call of class c may be served to a read-only
// client inside the 5 minutes a passkey unlock gave it: everything but a
// change of who is trusted.
func (c Class) AllowsUnlocked() bool { return c == Read || c == View || c == Write }

// IsWrite: c changes what others can notice (write or trust).
func (c Class) IsWrite() bool { return c == Write || c == Trust }

// Kind is the class of the command kind name: write when the table does not
// name it.
func Kind(name string) Class {
	if c, ok := kinds[name]; ok {
		return c
	}
	return Write
}

// Kinds is the table of commands, a copy, for the tests that walk it.
func Kinds() map[string]Class { return clone(kinds) }

func clone(m map[string]Class) map[string]Class {
	out := make(map[string]Class, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// RootProof is the one write a locked read-only client may send (decision
// 0051 2): a press of a Run as root card that carries the passkey's answer to
// the root helper's challenge. The helper checks the passkey itself; the
// host runs such a press through the helper only, and only for a root
// script (internal/core reducePress), so a locked client gains nothing else.
func RootProof(kind string, args map[string]any) bool {
	if kind != "action.run" {
		return false
	}
	tok, _ := args["rootToken"].(string)
	a, _ := args["assertion"].(map[string]any)
	return tok != "" && a != nil
}

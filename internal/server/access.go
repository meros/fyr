package server

// V0.access-classes (decision 0042 rule 2, Amendment 1 (5)): a caller that
// may only read and change its own view is refused a write, by the class the
// one table (internal/access) gives the route and the command.

import (
	"context"
	"net/http"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/api"
)

type readOnlyKey struct{}

// gate is what readOnly puts on a request: the refusal a write gets, and
// whether the caller is a read-only client inside its unlocked 5 minutes,
// which may write but never change who is trusted (V0.passkey-unlock).
type gate struct {
	refusal  map[string]any
	unlocked bool
}

func (g gate) allows(c access.Class) bool {
	if g.unlocked {
		return c.AllowsUnlocked()
	}
	return c.Allows()
}

// TrustRefusal is the body of the 403 an unlocked read-only client gets for
// a change of who is trusted (decision 0042 rule 5).
func TrustRefusal() map[string]any {
	return map[string]any{"ok": false, "trust": true, "error": "A read-only device never changes who is trusted, unlocked or not: do it from a full device or on the machine that runs Fyr."}
}

// LockedRefusal is the body of the 403 a read-only client's write gets
// (decision 0042 6): locked says the client is read-only, so the web client
// keeps what was typed and says so.
func LockedRefusal() map[string]any {
	return map[string]any{"ok": false, "locked": true, "error": "This device is read-only: it reads and changes its own view. Switch it back from a full device or with fyr device readonly."}
}

// readOnly marks a request whose caller may read and change its own view
// only; refusal is the body of the 403 a write gets.
func readOnly(r *http.Request, refusal map[string]any) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), readOnlyKey{}, gate{refusal: refusal}))
}

// unlockedOnly marks a request of a read-only client inside its unlocked 5
// minutes: it is refused only a change of who is trusted.
func unlockedOnly(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), readOnlyKey{}, gate{refusal: TrustRefusal(), unlocked: true}))
}

// gateOf is the gate readOnly or unlockedOnly put on a request; ok is false
// for a caller that may do anything.
func gateOf(r *http.Request) (gate, bool) {
	g, ok := r.Context().Value(readOnlyKey{}).(gate)
	return g, ok
}

// allowRoute answers 403 for a route the caller may not call. A route that
// carries a command is let through: the command's kind decides (allowKind).
func allowRoute(w http.ResponseWriter, r *http.Request) bool {
	g, ok := gateOf(r)
	if !ok {
		return true
	}
	if c := access.HostRoute(r.Method, r.URL.Path); c == access.ByKind || g.allows(c) {
		return true
	}
	api.WriteJSON(w, http.StatusForbidden, g.refusal)
	return false
}

// allowKind answers 403 for a command of a kind the caller may not send.
func allowKind(w http.ResponseWriter, r *http.Request, kind string) bool {
	g, ok := gateOf(r)
	if !ok || g.allows(access.Kind(kind)) {
		return true
	}
	api.WriteJSON(w, http.StatusForbidden, g.refusal)
	return false
}

// routeMux is a ServeMux that remembers its patterns, so a test walks every
// route of the host against the table.
type routeMux struct {
	*http.ServeMux
	patterns []string
}

func (m *routeMux) Handle(p string, h http.Handler) {
	m.patterns = append(m.patterns, p)
	m.ServeMux.Handle(p, h)
}

func (m *routeMux) HandleFunc(p string, h func(http.ResponseWriter, *http.Request)) {
	m.patterns = append(m.patterns, p)
	m.ServeMux.HandleFunc(p, h)
}

// RoutePatterns lists the patterns of the host protocol, the agents' /mcp
// included.
func (s *Server) RoutePatterns() []string {
	return s.routes(true).(*routeMux).patterns
}

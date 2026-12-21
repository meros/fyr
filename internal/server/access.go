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

// LockedRefusal is the body of the 403 a read-only client's write gets
// (decision 0042 6): locked says the client is read-only, so the web client
// keeps what was typed and says so.
func LockedRefusal() map[string]any {
	return map[string]any{"ok": false, "locked": true, "error": "This device is read-only: it reads and changes its own view. Switch it back from a full device or with fyr device readonly."}
}

// readOnly marks a request whose caller may read and change its own view
// only; refusal is the body of the 403 a write gets.
func readOnly(r *http.Request, refusal map[string]any) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), readOnlyKey{}, refusal))
}

// refusalOf is the refusal readOnly put on a request, nil for a caller that
// may write.
func refusalOf(r *http.Request) map[string]any {
	m, _ := r.Context().Value(readOnlyKey{}).(map[string]any)
	return m
}

// allowRoute answers 403 for a write route to a read-only caller. A route that
// carries a command is let through: the command's kind decides (allowKind).
func allowRoute(w http.ResponseWriter, r *http.Request) bool {
	no := refusalOf(r)
	if no == nil {
		return true
	}
	if c := access.HostRoute(r.Method, r.URL.Path); c == access.ByKind || c.Allows() {
		return true
	}
	api.WriteJSON(w, http.StatusForbidden, no)
	return false
}

// allowKind answers 403 for a command of a write kind to a read-only caller.
func allowKind(w http.ResponseWriter, r *http.Request, kind string) bool {
	no := refusalOf(r)
	if no == nil || access.Kind(kind).Allows() {
		return true
	}
	api.WriteJSON(w, http.StatusForbidden, no)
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

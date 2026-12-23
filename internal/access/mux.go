package access

import (
	"net/http"
	"strings"
)

// Mux is an http.ServeMux whose every route is registered with its class:
// the class is written once, beside the handler it guards. Class answers a
// request's class by the route the mux itself would serve it with; a request
// no route matches is write.
type Mux struct {
	mux     *http.ServeMux
	classes map[string]Class
	routes  []Route
}

// NewMux is an empty Mux.
func NewMux() *Mux { return &Mux{mux: http.NewServeMux(), classes: map[string]Class{}} }

// Handle registers h for pattern, with the class c of what it may change.
func (m *Mux) Handle(pattern string, c Class, h http.Handler) {
	m.mux.Handle(pattern, h)
	m.classes[pattern] = c
	m.routes = append(m.routes, Route{pattern, c})
}

// HandleFunc registers h for pattern, with the class c of what it may change.
func (m *Mux) HandleFunc(pattern string, c Class, h func(http.ResponseWriter, *http.Request)) {
	m.Handle(pattern, c, http.HandlerFunc(h))
}

func (m *Mux) ServeHTTP(w http.ResponseWriter, r *http.Request) { m.mux.ServeHTTP(w, r) }

// Routes are the mux's routes in the order they were registered.
func (m *Mux) Routes() []Route { return append([]Route(nil), m.routes...) }

// Patterns are the mux's patterns in the order they were registered.
func (m *Mux) Patterns() []string {
	out := make([]string, len(m.routes))
	for i, r := range m.routes {
		out[i] = r.Pattern
	}
	return out
}

// Class is the class of a request of method to path: the class of the route
// that serves it, write when none does. ByKind when the route carries a
// command; ByHost when it carries a host's call.
func (m *Mux) Class(method, path string) Class {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	r, err := http.NewRequest(method, "http://fyr.invalid"+path, nil)
	if err != nil {
		return Write
	}
	_, p := m.mux.Handler(r)
	if c, ok := m.classes[p]; ok {
		return c
	}
	return Write
}

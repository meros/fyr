package access

import (
	"fmt"
	"sort"
	"strings"
)

// Route is one route of a mux and the class it was registered with.
type Route struct {
	Pattern string
	Class   Class
}

// Listing is the text of routes.golden: one line per route, the host's
// first and then the front's, each sorted by pattern. A security review
// reads this one file to see what every route may change.
func Listing(host, front []Route) string {
	var b strings.Builder
	b.WriteString("# Every HTTP route of the host and of the front, and its access class\n")
	b.WriteString("# (internal/access): side, class, mux pattern. Generated from the\n")
	b.WriteString("# muxes: a change here is a change of what a route may do.\n")
	for _, side := range []struct {
		name   string
		routes []Route
	}{{"host", host}, {"front", front}} {
		rs := append([]Route(nil), side.routes...)
		sort.Slice(rs, func(i, j int) bool { return rs[i].Pattern < rs[j].Pattern })
		for _, r := range rs {
			fmt.Fprintf(&b, "%-5s %-5s %s\n", side.name, r.Class, r.Pattern)
		}
	}
	return b.String()
}

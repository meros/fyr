package front

import "github.com/meros/fyr/internal/server"

// The fronts of this package's tests forward to real hosts: they class a
// host's call by the host's routes, as fyrd's front does (Options.HostRoutes).
func init() { defaultHostRoutes = server.Routes() }

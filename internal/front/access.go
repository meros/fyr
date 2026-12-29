package front

// decision 0042 rule 2: the class of a browser's call to
// this front, by the class its route is registered with (mux), and for a
// host's call by the class of the host's route (Options.HostRoutes).

import (
	"embed"
	"strings"
	"sync"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/peer"
	"github.com/meros/fyr/internal/push"
	"github.com/meros/fyr/internal/session"
)

// frontKinds are the front's own commands, which frontCommandRoute takes.
var frontKinds = []string{
	KindProjectOrder, KindHostMark, KindProjectGroupSave, KindProjectGroupDelete,
	KindProjectLink, KindProjectUnlink, KindProjectShared, KindProjectAdd,
	KindProviderLink, KindProviderUnlink,
	KindThreadHandover, KindHostOrder, KindHostID,
}

// Routes are the front's browser routes with every optional part on, each
// with the class it is registered with in mux. The lock gate reads a call's
// class here, so a front given fewer parts classes a call alike. Its
// handlers never run.
func Routes() *access.Mux { return described() }

var described = sync.OnceValue(func() *access.Mux {
	var web embed.FS
	f := &Front{opt: Options{
		Auth:      &session.Store{},
		Peer:      &peer.Env{},
		Push:      (*push.Pusher)(nil),
		WellKnown: func() peer.WellKnown { return peer.WellKnown{} },
		Web:       web,
	}}
	return f.mux()
})

// defaultHostRoutes stands in for Options.HostRoutes when a front was given
// none. It is nil, except in this package's tests, whose fronts reach real
// hosts: hostroutes_test.go sets it to server.Routes, which this package
// may not import.
var defaultHostRoutes *access.Mux

// routeAccess is the class of a call to this front: its route's, and for a
// host's call (/api/h/<id>/…) the class of the host's route it carries, as
// stripHostPrefix forwards it; write when the front was given no host
// routes. ByKind when the call carries a command.
func (f *Front) routeAccess(method, path string) access.Class {
	c := Routes().Class(method, path)
	if c != access.ByHost {
		return c
	}
	after, ok := strings.CutPrefix(path, hostPrefix)
	if !ok {
		return access.Write
	}
	hr := f.opt.HostRoutes
	if hr == nil {
		hr = defaultHostRoutes
	}
	if hr == nil {
		return access.Write
	}
	_, rest, _ := strings.Cut(after, "/")
	return hr.Class(method, "/api/"+rest)
}

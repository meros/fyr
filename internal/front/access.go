package front

// V0.access-classes (decision 0042 rule 2): the class of a browser's call to
// this front, from the one table the hosts use too (internal/access).

import (
	"strings"

	"github.com/meros/fyr/internal/access"
)

// frontKinds are the front's own commands, which frontCommandRoute takes.
var frontKinds = []string{
	KindProjectOrder, KindHostMark, KindProjectGroupSave, KindProjectGroupDelete,
	KindProjectLink, KindProjectUnlink, KindProjectShared, KindProjectAdd,
	KindThreadHandover, KindHostOrder, KindHostID,
}

// routeAccess is the class of a call to this front: its route's, and for a
// host's call (/api/h/<id>/…) the class of the host's route it carries, as
// stripHostPrefix forwards it. ByKind when the call carries a command.
func routeAccess(method, path string) access.Class {
	c := access.FrontRoute(method, path)
	if c != access.ByHost {
		return c
	}
	after, ok := strings.CutPrefix(path, hostPrefix)
	if !ok {
		return access.Write
	}
	_, rest, _ := strings.Cut(after, "/")
	return access.HostRoute(method, "/api/"+rest)
}

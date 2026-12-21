package main

import (
	"io/fs"
	"net"

	"github.com/meros/fyr/internal/attach"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/provider"
)

// hostBase is what host.serve has before its first wire step: the config, the
// opened host and what it was started with. No step changes it.
//
// host.serve is the composition root: it runs the wire* steps in order, each
// in its own file, and each takes what it needs from the steps before it as
// arguments and returns what it makes. A step cannot read a part before the
// step that makes it has run, because that part is not in scope yet.
type hostBase struct {
	cfg      config
	h        *host
	eng      *engine.Engine     // h.eng
	reg      *provider.Registry // h.reg
	webFS    fs.FS
	hostName string
	data     string
	tree     *cgroup.Tree // nil without the cgroup tree
	rn       *kept        // nil without the launcher's runner
	ln       net.Listener // the main listener
	att      *attach.Store
}

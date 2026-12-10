// Package adapters is the one registry of the CLI adapters Fyr has built in
// (decision 0015, V0.adapter-registry). Every place that maps a profile's
// CLI id to an adapter asks Lookup; an id it does not know is an error, never
// a silent claude.
package adapters

import (
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/agycli"
	"github.com/meros/fyr/internal/cli/claudecli"
	"github.com/meros/fyr/internal/cli/picli"
)

// Default is the CLI a profile with no CLI id runs on.
const Default = claudecli.ID

// order is the built-in adapters, Default first: detection lists in it.
var order = []cli.Adapter{claudecli.Adapter{}, agycli.Adapter{}, picli.Adapter{}}

var builtin = func() map[string]cli.Adapter {
	m := map[string]cli.Adapter{}
	for _, a := range order {
		m[a.ID()] = a
	}
	return m
}()

// ID normalizes a profile's CLI id: "" is Default.
func ID(id string) string {
	if id == "" {
		return Default
	}
	return id
}

// Lookup is the built-in adapter for a CLI id ("" is Default).
func Lookup(id string) (cli.Adapter, bool) {
	a, ok := builtin[ID(id)]
	return a, ok
}

// All are the built-in adapters, Default first.
func All() []cli.Adapter { return append([]cli.Adapter{}, order...) }

// IDs are the built-in CLI ids, Default first.
func IDs() []string {
	out := make([]string, 0, len(order))
	for _, a := range order {
		out = append(out, a.ID())
	}
	return out
}

// ByLoginKind is the adapter whose cli-login the UI calls kind.
func ByLoginKind(kind string) (cli.Adapter, bool) {
	for _, a := range order {
		if k := a.Caps().LoginKind; k != "" && k == kind {
			return a, true
		}
	}
	return nil, false
}

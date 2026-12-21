// Package adapters is the one registry of the CLI adapters Fyr has built in
// (decision 0015, V0.adapter-registry). Every place that maps a profile's
// CLI id to an adapter asks Lookup; an id it does not know is an error, never
// a silent claude.
package adapters

import (
	"fmt"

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

// Get is Lookup with an error that names the id, for a caller that cannot go
// on without the adapter.
func Get(id string) (cli.Adapter, error) {
	if a, ok := Lookup(id); ok {
		return a, nil
	}
	return nil, fmt.Errorf("no CLI adapter %q", ID(id))
}

// All are the built-in adapters, Default first.
func All() []cli.Adapter { return append([]cli.Adapter{}, order...) }

// QuotaReaders are the built-in adapters that read their own login's quota,
// by quota kind (Caps.LoginQuota).
func QuotaReaders() map[string]cli.QuotaReader {
	out := map[string]cli.QuotaReader{}
	for _, a := range order {
		if r, ok := a.(cli.QuotaReader); ok && a.Caps().LoginQuota != "" {
			out[a.Caps().LoginQuota] = r
		}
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

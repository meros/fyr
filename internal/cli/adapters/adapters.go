// Package adapters is the one registry of the CLI adapters Fyr has built in
// (decision 0015, V0.adapter-registry). Every place that maps a profile's
// CLI id to an adapter asks Lookup; an id it does not know is an error, never
// a silent claude.
package adapters

import (
	"sort"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/agycli"
	"github.com/meros/fyr/internal/cli/claudecli"
)

// Default is the CLI a profile with no CLI id runs on.
const Default = claudecli.ID

var builtin = map[string]cli.Adapter{
	claudecli.ID: claudecli.Adapter{},
	agycli.ID:    agycli.Adapter{},
}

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

// IDs are the built-in CLI ids, sorted.
func IDs() []string {
	out := make([]string, 0, len(builtin))
	for id := range builtin {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

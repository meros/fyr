package api

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/meros/fyr/internal/core"
)

// ChangeView is a change as a thread shows it (V0.change-view): the stored
// record and what the engine derives for the owner when it builds the DTO.
// The derived fields are never stored, so no reducer or invariant can read
// a stale one. Its JSON is the record's with the derived keys at the places
// they had when they were fields of core.Change, so the wire is unchanged.
type ChangeView struct {
	core.Change
	// Ready is core.Ready of its PR (V0.97), after "after".
	Ready string `json:"ready,omitempty"`
	// Need is why it waits on the owner (core.ChangeNeed, V0.101); the
	// client only reads it. After "ready".
	Need *core.Need `json:"need,omitempty"`
	// CIStale is core.CIStale (V0.fresh-ci), for the merge card. After
	// "trainFresh".
	CIStale string `json:"ciStale,omitempty"`
	// Threads are the threads that reference a host record (#35), set only
	// on a record. After "observed".
	Threads []string `json:"threads,omitempty"`
}

// Records are the stored changes of views.
func Records(views []ChangeView) []core.Change {
	out := make([]core.Change, len(views))
	for i := range views {
		out[i] = views[i].Change
	}
	return out
}

// viewKeys are the derived keys and the record key each follows.
var viewKeys = []struct{ key, after string }{
	{"ready", "after"}, {"need", "ready"}, {"ciStale", "trainFresh"}, {"threads", "observed"},
}

// viewOrder is every key of a ChangeView by its place on the wire.
var viewOrder = sync.OnceValue(func() map[string]int {
	keys := jsonKeys(reflect.TypeOf(core.Change{}))
	for _, v := range viewKeys {
		i := slices.Index(keys, v.after)
		if i < 0 {
			panic("api: ChangeView: core.Change has no key " + v.after)
		}
		keys = append(keys[:i+1], append([]string{v.key}, keys[i+1:]...)...)
	}
	order := map[string]int{}
	for i, k := range keys {
		order[k] = i
	}
	return order
})

// MarshalJSON writes the record's keys and the derived ones in one object,
// in viewOrder.
func (v ChangeView) MarshalJSON() ([]byte, error) {
	base, err := json.Marshal(v.Change)
	if err != nil {
		return nil, err
	}
	type kv struct {
		key string
		val json.RawMessage
	}
	var pairs []kv
	dec := json.NewDecoder(bytes.NewReader(base))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		pairs = append(pairs, kv{t.(string), raw})
	}
	extra, err := json.Marshal(struct {
		Ready   string     `json:"ready,omitempty"`
		Need    *core.Need `json:"need,omitempty"`
		CIStale string     `json:"ciStale,omitempty"`
		Threads []string   `json:"threads,omitempty"`
	}{v.Ready, v.Need, v.CIStale, v.Threads})
	if err != nil {
		return nil, err
	}
	var add map[string]json.RawMessage
	if err := json.Unmarshal(extra, &add); err != nil {
		return nil, err
	}
	order := viewOrder()
	for _, x := range viewKeys {
		raw, ok := add[x.key]
		if !ok {
			continue
		}
		at := len(pairs)
		for i, p := range pairs {
			if order[p.key] > order[x.key] {
				at = i
				break
			}
		}
		pairs = append(pairs[:at], append([]kv{{x.key, raw}}, pairs[at:]...)...)
	}
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(p.key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(p.val)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// jsonKeys are t's JSON keys in the order encoding/json writes them, with
// the fields of an untagged embedded struct in its place.
func jsonKeys(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name == "-" || !f.IsExported() && !f.Anonymous {
			continue
		}
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			out = append(out, jsonKeys(f.Type)...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		out = append(out, name)
	}
	return out
}

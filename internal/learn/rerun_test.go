// V0.rerun-classes (decision 0036 (F)): the owner's rerunnable classes, kept per host.
package learn

import "testing"

// kv is the store's key-value table in memory.
type kv map[string]string

func (m kv) GetKV(k string) (string, error) { return m[k], nil }
func (m kv) SetKV(k, v string) error        { m[k] = v; return nil }

func TestRerunClassesAreKeptAndMatch(t *testing.T) {
	store := kv{}
	r := &RerunClasses{KV: store}
	r.Load()
	if len(r.List()) != 0 || r.Match("make test", "make test") != "" {
		t.Fatal("something is rerunnable by default")
	}
	for _, c := range []string{"make test", "  yarn   lint ", "make test"} {
		if err := r.Set(map[string]any{"add": c}); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.List(); len(got) != 2 || got[1] != "yarn lint" {
		t.Fatalf("list %q", got)
	}
	again := &RerunClasses{KV: store}
	again.Load()
	if len(again.List()) != 2 {
		t.Fatalf("not kept: %q", again.List())
	}
	for _, c := range []struct{ class, cmd, want string }{
		{"make test", "", "make test"},
		{"fyr: make test", "", "make test"}, // a job record's class carries its project
		{"", "cd web && make test 2>&1 | tail", "make test"},
		{"", "make testdata", ""},
		{"", "yarn lint --fix", "yarn lint"},
		{"go test ./...", "go test ./...", ""},
	} {
		if got := r.Match(c.class, c.cmd); got != c.want {
			t.Errorf("Match(%q, %q) = %q, want %q", c.class, c.cmd, got, c.want)
		}
	}
	if err := r.Set(map[string]any{"remove": "make test"}); err != nil || r.Match("make test", "") != "" {
		t.Fatalf("remove: %v %q", err, r.List())
	}
	if err := r.Set(map[string]any{"remove": "nope"}); err == nil {
		t.Fatal("removed an unknown class")
	}
	if err := r.Set(map[string]any{"add": " "}); err == nil {
		t.Fatal("added an empty class")
	}
}

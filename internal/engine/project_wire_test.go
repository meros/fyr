package engine

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

// A project's wire JSON keeps the top-level profile, model and effort beside
// providers: they are its first Primary entry. A client that still sends them
// to project.update edits that entry.
func TestProjectWireKeepsFirstProvider(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "fyr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := New(st)
	if err := e.Load(); err != nil {
		t.Fatal(err)
	}
	r := e.Command(api.Cmd{CommandID: "c", Action: "project.create", Args: core.Args{"name": "Acme"}})
	if !r.OK {
		t.Fatalf("project.create: %+v", r)
	}
	id := r.Result.(map[string]any)["id"].(string)
	wire := func() map[string]any {
		t.Helper()
		for _, p := range e.Projects() {
			if p.ID != id {
				continue
			}
			b, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			return m
		}
		t.Fatal("project not listed")
		return nil
	}
	str := func(m map[string]any, k string) string {
		s, _ := m[k].(string)
		return s
	}
	entry := func(profile, model string) map[string]any {
		m := map[string]any{"profile": profile}
		if model != "" {
			m["model"] = model
		}
		return m
	}
	steps := []struct {
		name                          string
		args                          core.Args
		profile, model, effort, wantP string
	}{
		{"legacy profile", core.Args{"profile": "claude", "model": "", "effort": ""}, "claude", "", "", `{"primary":[{"profile":"claude"}]}`},
		{"legacy model", core.Args{"model": "opus"}, "claude", "opus", "", `{"primary":[{"profile":"claude","model":"opus"}]}`},
		{"legacy effort", core.Args{"effort": "high"}, "claude", "opus", "high", `{"primary":[{"profile":"claude","model":"opus","effort":"high"}]}`},
		{"providers", core.Args{"providers": map[string]any{"primary": []any{entry("codex", "o3"), entry("claude", "")}}}, "codex", "o3", "", `{"primary":[{"profile":"codex","model":"o3"},{"profile":"claude"}]}`},
		{"legacy profile over two", core.Args{"profile": "pi", "model": "", "effort": ""}, "pi", "", "", `{"primary":[{"profile":"pi"},{"profile":"claude"}]}`},
		{"legacy none drops the first", core.Args{"profile": ""}, "claude", "", "", `{"primary":[{"profile":"claude"}]}`},
		{"legacy none drops the last", core.Args{"profile": ""}, "", "", "", `null`},
		{"providers fallback only", core.Args{"providers": map[string]any{"fallback": []any{entry("claude", "")}}}, "", "", "", `{"fallback":[{"profile":"claude"}]}`},
		{"providers null", core.Args{"providers": nil}, "", "", "", `null`},
	}
	for _, s := range steps {
		s.args["id"] = id
		if r := e.Command(api.Cmd{CommandID: s.name, Action: "project.update", Args: s.args}); !r.OK {
			t.Fatalf("%s: %+v", s.name, r)
		}
		m := wire()
		var pol *core.ProviderPolicy
		raw, _ := json.Marshal(m["providers"])
		if err := json.Unmarshal(raw, &pol); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(pol)
		if str(m, "profile") != s.profile || str(m, "model") != s.model || str(m, "effort") != s.effort || string(b) != s.wantP {
			t.Fatalf("%s: profile=%q model=%q effort=%q providers=%s", s.name, str(m, "profile"), str(m, "model"), str(m, "effort"), b)
		}
	}
}

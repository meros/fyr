package engine

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

var updateHostCmdGolden = flag.Bool("update-hostcmd", false, "rewrite testdata/hostcmd.golden")

// hostCmdRunner records the provider commands it is given.
type hostCmdRunner struct{ calls *[]string }

func (r hostCmdRunner) Run(c api.Cmd) api.Reply {
	*r.calls = append(*r.calls, "Providers.Run "+c.Action+" "+goldenJSON(c.Args))
	if c.Action == "provider.delete" {
		return api.Reply{Error: "no such provider", Status: 404}
	}
	return api.Reply{OK: true, Result: map[string]any{"id": "p1"}}
}

func goldenJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "!" + err.Error()
	}
	return string(b)
}

// The owner's host commands answer the same bytes and hand the host the same
// values, whatever declares them: every command's reply (status, error,
// result) and every call it makes on the host, for good and bad args, against
// testdata/hostcmd.golden. Run with -update-hostcmd to rewrite it.
func TestHostCommandsGolden(t *testing.T) {
	e, _, _ := bare(t)
	var calls []string
	call := func(f string, a ...any) { calls = append(calls, f+" "+goldenJSON(a)) }
	fail := errors.New("the host said no")
	e.DeployNow = func() error { call("DeployNow"); return nil }
	e.UpdateNow = func() error { call("UpdateNow"); return fail }
	e.SetupFix = func(action string, args map[string]any) (any, error) {
		call("SetupFix", action, args)
		if action == "bad" {
			return nil, fail
		}
		return map[string]any{"fixed": action}, nil
	}
	e.JobReset = func(c string) bool { call("JobReset", c); return c == "make test" }
	e.UndeclaredSettings = func(a map[string]any) error { call("UndeclaredSettings", a); return nil }
	e.HeavyRemove = func(p string) bool { call("HeavyRemove", p); return p == "make check" }
	e.ServicePatterns = func(add, remove string) error { call("ServicePatterns", add, remove); return nil }
	e.LeftoverEnd = func(id string) error { call("LeftoverEnd", id); return nil }
	e.LeftoverKeep = func(id string, d time.Duration) error { call("LeftoverKeep", id, d.String()); return nil }
	e.TempRemove = func(p string) error { call("TempRemove", p); return nil }
	e.RerunSet = func(a map[string]any) error { call("RerunSet", a); return nil }
	e.Providers = hostCmdRunner{&calls}

	type c struct {
		kind string
		args map[string]any
	}
	cases := []c{
		{"host.deployNow", nil},
		{"host.updateNow", nil},
		{"host.setupFix", map[string]any{"action": "clt", "extra": 1.0}},
		{"host.setupFix", map[string]any{"action": "bad"}},
		{"host.setupFix", nil},
		{"provider.create", map[string]any{"name": "x"}},
		{"provider.delete", map[string]any{"id": "p1"}},
		{"provider.refreshModels", map[string]any{"id": "claude"}},
		{"host.jobReset", map[string]any{"class": " make test "}},
		{"host.jobReset", map[string]any{"class": "nope"}},
		{"host.jobReset", map[string]any{"class": 3.0}},
		{"host.jobReset", nil},
		{"host.heavyRemove", map[string]any{"pattern": " make check "}},
		{"host.heavyRemove", map[string]any{"pattern": "gone"}},
		{"host.heavyRemove", map[string]any{"pattern": strings.Repeat("x", 301)}},
		{"host.servicePatterns", map[string]any{"add": " rails server "}},
		{"host.servicePatterns", map[string]any{"remove": "x", "add": 1.0}},
		{"host.servicePatterns", map[string]any{}},
		{"host.rerunClasses", map[string]any{"add": " make test "}},
		{"host.rerunClasses", map[string]any{"remove": "make test"}},
		{"host.rerunClasses", map[string]any{"add": "a", "remove": "b"}},
		{"host.rerunClasses", map[string]any{}},
		{"host.undeclaredSettings", map[string]any{"on": false, "cpu": 0.5, "memory": 1.0, "after": 60.0}},
		{"host.undeclaredSettings", map[string]any{"cpu": 0.25}},
		{"host.undeclaredSettings", map[string]any{"on": "yes"}},
		{"host.undeclaredSettings", map[string]any{"cpu": 0.0}},
		{"host.undeclaredSettings", map[string]any{"memory": "x"}},
		{"host.undeclaredSettings", map[string]any{"after": 10.0}},
		{"host.undeclaredSettings", map[string]any{"other": 1.0}},
		{"host.slotOrder", map[string]any{"owners": []any{" t_a ", "", 3.0, "t_b"}}},
		{"host.slotOrder", map[string]any{"owners": "t_a"}},
		{"host.heavyQueue", map[string]any{"thread": "t_a", "action": "front"}},
		{"host.heavyQueue", map[string]any{"thread": "t_a", "action": "cancel"}},
		{"host.heavyQueue", map[string]any{"thread": " ", "action": "front"}},
		{"host.heavyQueue", map[string]any{"thread": "t_a", "action": "jump"}},
		{"host.calmLine", map[string]any{"thread": "t_a", "action": "first"}},
		{"host.calmLine", map[string]any{"thread": "t_a", "action": "jump"}},
		{"host.invariantFix", map[string]any{"id": " nope "}},
		{"host.invariantFix", map[string]any{"id": ""}},
		{"host.invariantDismiss", map[string]any{"id": "nope"}},
		{"host.invariantDismiss", map[string]any{"id": strings.Repeat("x", 65)}},
		{"host.leftoverEnd", map[string]any{"id": " 1@2 "}},
		{"host.leftoverEnd", map[string]any{}},
		{"host.leftoverKeep", map[string]any{"id": "1@2"}},
		{"host.leftoverKeep", map[string]any{"id": "1@2", "hours": 2.5}},
		{"host.leftoverKeep", map[string]any{"id": "1@2", "hours": 500.0}},
		{"host.leftoverKeep", map[string]any{"id": "1@2", "hours": "2"}},
		{"host.tempRemove", map[string]any{"path": " /tmp/x "}},
		{"host.tempRemove", map[string]any{"path": "relative"}},
		{"host.autoDeploy", map[string]any{"on": false}},
		{"host.autoDeploy", map[string]any{"on": "yes"}},
		{"host.freezeAll", map[string]any{"on": true}},
		{"host.freezeAll", map[string]any{"on": false}},
		{"host.freezeAll", map[string]any{}},
		{"host.systemAgents", map[string]any{"job": "poems"}},
		{"host.systemAgents", map[string]any{"job": core.JobTitle, "clear": true}},
		{"host.systemAgents", map[string]any{"job": core.JobTitle, "clear": "yes"}},
		{"host.hostOrder", map[string]any{"names": []any{" b ", "a", "a", "", 1.0}, "at": "2026-11-15T11:00:00.5+01:00"}},
		{"host.hostOrder", map[string]any{"names": []any{"c"}, "ids": []any{"i1", " i2 ", "i1"}, "at": "2026-11-15T11:00:00Z"}},
		{"host.hostOrder", map[string]any{"names": []any{"d"}, "ids": "x", "at": "2026-11-15T12:00:00Z"}},
		{"host.hostOrder", map[string]any{"names": []any{"old"}, "at": "2020-01-01T00:00:00Z"}},
		{"host.hostOrder", map[string]any{"names": []any{}, "ids": []any{}, "at": "2026-11-15T13:00:00Z"}},
		{"host.hostOrder", map[string]any{"names": "x", "at": "2026-11-15T12:00:00Z"}},
		{"host.hostOrder", map[string]any{"names": []any{"x"}, "at": "yesterday"}},
		{"host.hostMarks", map[string]any{"at": "2026-11-15T11:00:00+01:00", "marks": map[string]any{
			"h1": map[string]any{"icon": "laptop", "color": "teal"},
			"h2": map[string]any{"by": map[string]any{"icon": "owner", "color": "agent"}},
			"h3": map[string]any{},
			"h4": map[string]any{"color": "red", "by": map[string]any{"color": "owner"}},
		}}},
		{"host.hostMarks", map[string]any{"at": "2026-11-15T12:00:00Z", "marks": map[string]any{}}},
		{"host.hostMarks", map[string]any{"at": "2026-11-15T12:00:00Z", "marks": map[string]any{"h1": "x"}}},
		{"host.hostMarks", map[string]any{"at": "2026-11-15T12:00:00Z", "marks": map[string]any{"h1": map[string]any{"color": "Not A Colour"}}}},
		{"host.hostMarks", map[string]any{"at": "2026-11-15T12:00:00Z"}},
		{"host.hostMarks", map[string]any{"marks": map[string]any{}}},
		{"host.projectGroupsSet", map[string]any{"groups": []any{map[string]any{"id": "g_acme", "name": "Acme", "updatedAt": "2026-11-15T10:00:00Z"}}}},
		{"host.projectGroupsSet", map[string]any{"groups": []any{map[string]any{"id": "g_acme", "name": "Acme"}, map[string]any{"id": "g_acme", "name": "Acme"}}}},
		{"host.projectGroupsSet", map[string]any{"groups": "x"}},
		{"host.projectGroupsSet", map[string]any{}},
		{"projectGroup.setProviders", map[string]any{"groupId": " g_acme ", "policy": map[string]any{"primary": "claude"}}},
		{"projectGroup.setProviders", map[string]any{"groupId": "g_acme", "policy": nil}},
		{"projectGroup.setProviders", map[string]any{"groupId": "g_nope", "policy": map[string]any{}}},
		{"projectGroup.setProviders", map[string]any{"groupId": "acme"}},
		{"projectGroup.setProviders", map[string]any{"groupId": "g_acme", "policy": "x"}},
	}
	var out strings.Builder
	for i, k := range cases {
		calls = nil
		r := e.Command(api.Cmd{CommandID: fmt.Sprintf("g%d", i), Action: k.kind, Args: k.args})
		fmt.Fprintf(&out, "%s %s\n  reply %d %s\n", k.kind, goldenJSON(k.args), r.Status, goldenJSON(r))
		for _, c := range calls {
			fmt.Fprintf(&out, "  %s\n", c)
		}
		// Only the owner sends them.
		if r := e.submit(core.Input{Source: core.FromAgent, Kind: k.kind, Args: core.Args(k.args), CmdID: fmt.Sprintf("a%d", i)}); r.OK || r.Status != 400 {
			fmt.Fprintf(&out, "  agent %s\n", goldenJSON(r))
		}
	}
	path := filepath.Join("testdata", "hostcmd.golden")
	if *updateHostCmdGolden {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := 0; i < len(gl) || i < len(wl); i++ {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Errorf("line %d:\n got  %s\n want %s", i+1, g, w)
			}
		}
	}
}

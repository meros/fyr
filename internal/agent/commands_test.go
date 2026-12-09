package agent

import (
	"testing"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
)

// SPEC 0.5 V0.79 (1): the composer's list leaves out the CLI's internal
// commands (a "__" name) and the ones that drive its terminal screen or a
// setting Fyr has its own control for. Names from a live list, 16 Nov.
func TestCommandsLeaveOutInternalAndTerminalOnes(t *testing.T) {
	t.Parallel()
	var raw []any
	for _, n := range []string{
		"morning-coordinator", "dev:review", "compact", "init", "security-review",
		"__remote-workflow", "workflow-launch-exec", "heapdump", "reload-plugins", "reload-skills",
		"color", "focus", "autocompact", "auto-mode-setup", "effort", "rename", "clear",
	} {
		raw = append(raw, cli.Msg{"name": n, "description": n})
	}
	got := map[string]bool{}
	for _, c := range commandsOf(cli.Msg{"response": cli.Msg{"commands": raw}}) {
		got[c.Name] = true
	}
	for _, keep := range []string{"morning-coordinator", "dev:review", "compact", "init", "security-review"} {
		if !got[keep] {
			t.Errorf("%s is missing", keep)
		}
	}
	for _, drop := range []string{"__remote-workflow", "workflow-launch-exec", "heapdump", "reload-plugins", "reload-skills", "color", "focus", "autocompact", "auto-mode-setup", "effort", "rename", "clear"} {
		if got[drop] {
			t.Errorf("%s is in the list", drop)
		}
	}
}

// SPEC 0.5 V0.79 (1), V0.agy-skills-discovery: a cli.Commands event arriving
// during a session filters internal and terminal-only commands and forwards the
// list to OnCommands with the session's thread, profile and folder.
func TestCommandsEventUpdatesOnCommands(t *testing.T) {
	t.Parallel()
	var gotThread, gotProfile, gotCwd string
	var gotCmds []core.Command
	m := &Manager{cfg: Config{
		OnCommands: func(thread, profile, cwd string, cmds []core.Command) {
			gotThread, gotProfile, gotCwd, gotCmds = thread, profile, cwd, cmds
		},
	}}
	s := &session{thread: "t1", profile: "antigravity", cwd: "/work/acme", digest: newDigest()}
	m.on(s, cli.Commands{Commands: []cli.Command{
		{Name: "/fyr-improve", Description: "Improve Fyr", ArgumentHint: "24h"},
		{Name: "clear", Description: "Clear screen"},
		{Name: "__internal", Description: "Internal"},
		{Name: "fyr-improve", Description: "Duplicate"},
		{Name: "plan", Description: "Plan carefully"},
	}}, 0)

	if gotThread != "t1" || gotProfile != "antigravity" || gotCwd != "/work/acme" {
		t.Fatalf("OnCommands target = (%q, %q, %q), want (t1, antigravity, /work/acme)", gotThread, gotProfile, gotCwd)
	}
	if len(gotCmds) != 2 || gotCmds[0].Name != "fyr-improve" || gotCmds[0].ArgumentHint != "24h" || gotCmds[1].Name != "plan" {
		t.Fatalf("OnCommands cmds = %+v, want [fyr-improve plan]", gotCmds)
	}
}

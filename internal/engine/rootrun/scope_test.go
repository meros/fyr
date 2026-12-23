package rootrun

import (
	"strings"
	"testing"
)

func TestPolkitAgentFromProcesses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		names  []string
		pkexec bool
		want   string
	}{
		{[]string{"polkit-gnome-authentication-agent-1"}, true, ""},
		{[]string{"polkit-kde-authentication-agent-1", "bash"}, true, ""},
		{[]string{"hyprpolkitagent"}, true, ""},
		{[]string{"swaypplet polkit-agent"}, true, ""}, // the owner's desktop: the role is an argument
		{[]string{"lxpolkit"}, true, ""},
		{[]string{"polkitd --no-debug", "polkit-agent-helper-1 o", "firefox"}, true, "no polkit authentication agent runs in your session"},
		{[]string{"polkit-gnome-authentication-agent-1"}, false, "pkexec is not installed"},
	}
	for _, c := range cases {
		if got := promptFrom(c.names, c.pkexec, true); got != c.want {
			t.Errorf("%v %v: got %q, want %q", c.names, c.pkexec, got, c.want)
		}
	}
}

func TestRootArgv(t *testing.T) {
	t.Parallel()
	got := strings.Join(Argv("/srv/x", []string{"bash", "-c", "ls"}, "/usr/bin/env", "/bin:/usr/bin", nil), " ")
	if got != "pkexec /usr/bin/env --chdir=/srv/x PATH=/bin:/usr/bin bash -c ls" {
		t.Fatalf("argv: %q", got)
	}
}

// V0.root-user-scope: an agent that runs is no help when pkexec cannot reach
// a session from fyrd.
func TestRootPromptNoSession(t *testing.T) {
	t.Parallel()
	if got := promptFrom([]string{"swaypplet polkit-agent"}, true, false); !strings.Contains(got, "outside your login session") {
		t.Fatalf("got %q", got)
	}
}

func TestCgroupOwner(t *testing.T) {
	t.Parallel()
	cases := map[string]int{
		"/user.slice/user-1000.slice/session-3.scope":                          1000,
		"/user.slice/user-1000.slice/user@1000.service/app.slice/run-r1.scope": 1000,
		"/user.slice/user-1000.slice":                                          1000,
		"/system.slice/fyr.service":                                            -1,
		"/ui.slice/fyr.service":                                                -1,
		"/fyr.slice/fyr-agents.slice/fyr-agent-t1.scope":                       -1,
		"/user.slice/user-abc.slice/x.scope":                                   -1,
		"/user.slice/user-01000.slice/x.scope":                                 -1,
		"/":                                                                    -1,
	}
	for path, want := range cases {
		if got := cgroupOwner(path); got != want {
			t.Errorf("%s: got %d, want %d", path, got, want)
		}
	}
}

func TestRootScope(t *testing.T) {
	t.Parallel()
	const run, sh, rt = "/bin/systemd-run", "/bin/sh", "/run/user/1000"
	// In the owner's session or user manager: pkexec runs directly.
	for _, cg := range []string{"0::/user.slice/user-1000.slice/session-3.scope\n", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/fyr.service\n", ""} {
		if s := scopeFrom(cg, 1000, rt, true, run, sh); s.Wrap != nil || !s.Session {
			t.Errorf("%q: %+v", cg, s)
		}
	}
	// A system service: the scope of the owner's user manager.
	s := scopeFrom("0::/ui.slice/fyr.service\n", 1000, rt, true, run, sh)
	got := strings.Join(Argv("/srv/x", []string{"bash", "-c", "id -u"}, "/bin/env", "/bin", s.Wrap), "|")
	want := "/bin/env|XDG_RUNTIME_DIR=/run/user/1000|DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus|/bin/systemd-run|--user|--scope|--quiet|--collect|--|/bin/sh|-c|\"$@\"; exit $?|sh|pkexec|/bin/env|--chdir=/srv/x|PATH=/bin|bash|-c|id -u"
	if !s.Session || got != want {
		t.Fatalf("argv:\n got %s\nwant %s", got, want)
	}
	// Another user's slice counts as outside too.
	if s := scopeFrom("0::/user.slice/user-1001.slice/session-4.scope\n", 1000, rt, true, run, sh); s.Wrap == nil {
		t.Errorf("other user's slice: %+v", s)
	}
	// No systemd-run or no user manager: no wrap, and no session to ask in.
	for _, s := range []Scope{scopeFrom("0::/ui.slice/fyr.service\n", 1000, rt, true, "", sh), scopeFrom("0::/ui.slice/fyr.service\n", 1000, rt, false, run, sh)} {
		if s.Wrap != nil || s.Session {
			t.Errorf("no wrap possible: %+v", s)
		}
	}
}

package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/front"
	"github.com/meros/fyr/internal/tailnet"
)

// SPEC 0.5 V0.80: the module's cgroups block, as nix/module.nix writes it;
// a config without one has none (off).
func TestV080ConfigCgroups(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"cgroups": {"enable": true, "serverMemoryLow": "1G", "agentsCpuMax": "400000 100000",
	  "agentsMemoryHigh": "13G", "agentsMemoryMax": "14G", "agentsMemorySwapMax": "16G"}}`), 0o600)
	c := mustLoad(t, p)
	if g := c.Cgroups; g == nil || !g.Enable || g.ServerMemoryLow != "1G" || g.AgentsCPUMax != "400000 100000" ||
		g.AgentsMemoryHigh != "13G" || g.AgentsMemoryMax != "14G" || g.AgentsMemorySwapMax != "16G" {
		t.Fatalf("%+v", c.Cgroups)
	}
	if c := mustLoad(t, filepath.Join(t.TempDir(), "none.json")); c.Cgroups != nil {
		t.Fatalf("%+v", c.Cgroups)
	}
}

// SPEC 0.5 V0.44: the config's quota map, by profile id, wins over a
// profile's own quota; a profile in neither keeps none.
func TestConfigQuotaByProfile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{
	  "profiles": [
	    {"id": "claudeAlt", "name": "Claude", "binary": "claude"},
	    {"id": "claudeAcme", "name": "Claude (acme)", "binary": "claude-acme", "quota": {"kind": "none"}},
	    {"id": "claudeDeepseek", "name": "DeepSeek", "binary": "claude-deepseek", "quota": {"kind": "deepseek", "keyEnv": "A"}}
	  ],
	  "quota": {
	    "claudeAcme": {"kind": "anthropic-oauth", "configDir": "~/.claude-acme"},
	    "claudeDeepseek": {"kind": "deepseek", "keyFile": "/run/secrets/deepseek"}
	  }
	}`), 0o600)
	c := mustLoad(t, p)
	ps := c.Profiles
	if ps[0].Quota != nil || ps[1].Quota.Kind != "anthropic-oauth" || ps[1].Quota.ConfigDir != "~/.claude-acme" ||
		ps[2].Quota.KeyFile != "/run/secrets/deepseek" || ps[2].Quota.KeyEnv != "" {
		t.Fatalf("%+v %+v %+v", ps[0].Quota, ps[1].Quota, ps[2].Quota)
	}
	qs := quotaProfiles(ps)
	if qs[1].Binary != "claude-acme" || qs[2].Spec.Kind != "deepseek" {
		t.Fatalf("%+v", qs)
	}
}

// SPEC 0.5 V0.51: -hosts still parses (an older unit file keeps starting);
// V0.observe-gone: what it names is not followed.
func TestRoleFlags(t *testing.T) {
	hs, err := parseHosts("host-b=http://host-b:7778, laptop=http://100.64.0.5:7778")
	if err != nil || len(hs) != 2 || hs[0].Name != "host-b" || hs[1].URL != "http://100.64.0.5:7778" {
		t.Fatalf("%+v %v", hs, err)
	}
	if _, err := parseHosts("nourl"); err == nil {
		t.Fatal("a host without a url was accepted")
	}
	c := mustLoad(t, filepath.Join(t.TempDir(), "none.json"))
	if c.Role != "" || len(c.Hosts) != 0 || c.HostListen != "" {
		t.Fatalf("a missing config must leave the role to the default (both): %+v", c)
	}
}

// V0.observe-gone: configured hosts and hostListen are ignored with a note
// each, never a fatal problem, and a front needs no hosts in its config.
func TestTheOldLinkSettingsAreIgnoredWithANote(t *testing.T) {
	c := config{Role: "front", Hosts: []front.HostConfig{{Name: "host-b", URL: "http://100.64.0.5:7778"}}, HostListen: "tailnet:7778"}
	var notes []string
	for _, e := range c.validate() {
		p := e.(configProblem)
		if p.Field == "hosts[0]" || p.Field == "hostListen" {
			if p.Fatal {
				t.Errorf("%s is fatal", p.Field)
			}
			notes = append(notes, p.Field)
		} else if p.Fatal {
			t.Errorf("a fatal problem: %+v", p)
		}
	}
	if len(notes) != 2 {
		t.Fatalf("notes %v", notes)
	}
	if fatalProblem((config{Role: "front"}).validate()) != nil {
		t.Error("a front without configured hosts is refused")
	}
}

// V0.155 (decision 0030 slice 0): tailscaled's socket is configurable, so a
// scratch fyrd talks to a fake one; empty is the default.
func TestTailscaleSocketConfig(t *testing.T) {
	if got := (config{}).tsSocket(); got != tailnet.DefaultSocket {
		t.Errorf("default %q", got)
	}
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"tailscaleSocket": "/tmp/x/ts.sock"}`), 0o600)
	c := mustLoad(t, p)
	if got := c.tsSocket(); got != "/tmp/x/ts.sock" {
		t.Errorf("configured %q", got)
	}
}

// V0.owner-without-tailnet (#197): override never falls back to tailnet.Self;
// ownerLogin comes only from config or -owner-login (or the roster).
func TestOverrideDoesNotFallBackToTailnetSelf(t *testing.T) {
	dir, err := os.MkdirTemp("", "fyrcfg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "ts.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Self":{"UserID":1,"DNSName":"box.tail.ts.net."},"User":{"1":{"LoginName":"tailnet@example.com"}}}`))
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	// Sanity check: the fake tailscaled answers tailnet.Self.
	if login, _, err := tailnet.Self(context.Background(), sock); err != nil || login != "tailnet@example.com" {
		t.Fatalf("fake tailscaled: %q %v", login, err)
	}
	c := config{TailscaleSocket: sock}
	mustOverride(t, &c, "", "", "", "", "")
	if c.OwnerLogin != "" {
		t.Fatalf("override fell back to tailnet.Self: got %q, want empty", c.OwnerLogin)
	}
	c2 := config{TailscaleSocket: sock, OwnerLogin: "cfg@example.com"}
	mustOverride(t, &c2, "", "", "", "", "")
	if c2.OwnerLogin != "cfg@example.com" {
		t.Fatalf("config ownerLogin lost: %q", c2.OwnerLogin)
	}
	mustOverride(t, &c2, "", "flag@example.com", "", "", "")
	if c2.OwnerLogin != "flag@example.com" {
		t.Fatalf("-owner-login did not override config: %q", c2.OwnerLogin)
	}
}

func mustLoad(t *testing.T, path string) config {
	t.Helper()
	c, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustOverride(t *testing.T, c *config, listen, ownerLogin, role, hosts, hostListen string) {
	t.Helper()
	if err := c.override(listen, ownerLogin, role, hosts, hostListen); err != nil {
		t.Fatal(err)
	}
}

// V0.config-validate: a config that is not JSON is an error loadConfig
// returns (main stops on it); a missing file is the defaults.
func TestLoadConfigBadJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"role": "host",`), 0o600)
	if _, err := loadConfig(p); err == nil || !strings.Contains(err.Error(), p) {
		t.Fatalf("bad JSON: %v", err)
	}
	if _, err := loadConfig(filepath.Join(t.TempDir(), "none.json")); err != nil {
		t.Fatalf("missing file: %v", err)
	}
}

// V0.config-validate: -hosts that does not parse is override's error, not an exit.
func TestOverrideBadHostsFlag(t *testing.T) {
	c := config{}
	if err := c.override("", "", "", "nourl", ""); err == nil {
		t.Fatal("a -hosts entry without a url was accepted")
	}
}

// V0.config-validate: validate finds the role, channel, updateKey and hosts
// problems in one pass; a problem is fatal only when the role cannot run,
// and a warning when fyrd has a fallback.
func TestConfigValidate(t *testing.T) {
	type want struct {
		field string
		fatal bool
	}
	for _, tc := range []struct {
		name string
		c    config
		want []want
	}{
		{"defaults", config{}, nil},
		{"good", config{Role: "front", UpdateChannel: "stable"}, nil},
		{"pinned version", config{UpdateChannel: "v1.2.3"}, nil},
		{"bad role", config{Role: "server"}, []want{{"role", true}}},
		{"bad channel", config{UpdateChannel: "nightly"}, []want{{"updateChannel", false}}},
		{"bad key", config{UpdateKey: "not-a-key"}, []want{{"updateKey", false}}},
		// V0.observe-gone: configured hosts are a note each; a front needs none.
		{"front with configured hosts", config{Role: "front", Hosts: []front.HostConfig{{Name: "host-a", URL: "host-a"}}},
			[]want{{"hosts[0]", false}}},
		{"both with two hosts and hostListen", config{HostListen: "tailnet:7778", Hosts: []front.HostConfig{{Name: "host-a", URL: "::"}, {Name: "host-b", URL: "http://host-b"}}},
			[]want{{"hosts[0]", false}, {"hosts[1]", false}, {"hostListen", false}}},
		{"all at once", config{Role: "nope", UpdateChannel: "x", UpdateKey: "y"},
			[]want{{"role", true}, {"updateChannel", false}, {"updateKey", false}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errs := tc.c.validate()
			if len(errs) != len(tc.want) {
				t.Fatalf("%d problems, want %d: %v", len(errs), len(tc.want), errs)
			}
			fatal := false
			for i, err := range errs {
				var p configProblem
				if !errors.As(err, &p) || p.Field != tc.want[i].field || p.Fatal != tc.want[i].fatal {
					t.Errorf("problem %d: %+v, want %+v", i, err, tc.want[i])
				}
				fatal = fatal || p.Fatal
			}
			if got := fatalProblem(errs) != nil; got != fatal {
				t.Errorf("fatalProblem = %v, want %v", got, fatal)
			}
		})
	}
}

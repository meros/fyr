package claudecli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// SPEC 0.5 V0.50: the adapter sets what a wrapper used to set, per auth kind.
func TestEnvPerAuth(t *testing.T) {
	a := Adapter{}
	env, err := a.Env(cli.Launch{Auth: cli.Auth{Kind: cli.CLILogin}})
	if err != nil || len(env) != 0 {
		t.Fatalf("main login: %v %v", env, err)
	}
	env, _ = a.Env(cli.Launch{Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "/x/.claude-acme"}})
	if !slices.Equal(env, []string{"CLAUDE_CONFIG_DIR=/x/.claude-acme"}) {
		t.Fatalf("account: %v", env)
	}
	env, _ = a.Env(cli.Launch{Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "/x/n"}, Key: "tok"})
	if !slices.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN=tok") {
		t.Fatalf("login token: %v", env)
	}
	env, _ = a.Env(cli.Launch{Auth: cli.Auth{Kind: cli.APIKey, Secret: "router"}, Key: "sk-1",
		Endpoint: cli.Endpoint{BaseURL: "https://openrouter.ai/api", ModelEnv: map[string]string{"ANTHROPIC_DEFAULT_HAIKU_MODEL": "z", "ANTHROPIC_MODEL": "m"}}})
	want := []string{"ANTHROPIC_BASE_URL=https://openrouter.ai/api", "ANTHROPIC_AUTH_TOKEN=sk-1", "ANTHROPIC_API_KEY=", "ANTHROPIC_DEFAULT_HAIKU_MODEL=z", "ANTHROPIC_MODEL=m"}
	if !slices.Equal(env, want) {
		t.Fatalf("endpoint: %v", env)
	}
	env, _ = a.Env(cli.Launch{Auth: cli.Auth{Kind: cli.APIKey}, Key: "sk-ant"})
	if !slices.Equal(env, []string{"ANTHROPIC_API_KEY=sk-ant"}) {
		t.Fatalf("anthropic key: %v", env)
	}
	if _, err := a.Env(cli.Launch{Auth: cli.Auth{Kind: cli.APIKey}}); err == nil {
		t.Fatal("api-key without a key must fail")
	}
}

func TestArgs(t *testing.T) {
	got := strings.Join(Args(cli.Launch{Model: "claude-opus-5-5", Effort: "high", Session: "s", Resume: true, MCPConfigFile: "/run/mcp.json", AllowedTools: []string{"mcp__fyr__*"}}), " ")
	if got != "--model claude-opus-5-5 --effort high --resume s --permission-mode auto --mcp-config /run/mcp.json --allowedTools mcp__fyr__*" {
		t.Fatal(got)
	}
	if strings.Contains(strings.Join(Args(cli.Launch{Session: "s"}), " "), "--effort") {
		t.Fatal("no effort asked")
	}
	// V0.wakeups-via-watch: the CLI's own timers are off.
	got = strings.Join(Args(cli.Launch{Session: "s", DisallowedTools: []string{"CronCreate", "CronDelete", "ScheduleWakeup"}}), " ")
	if !strings.Contains(got, "--disallowedTools CronCreate,CronDelete,ScheduleWakeup") {
		t.Fatal(got)
	}
}

func TestEffortFor(t *testing.T) {
	ms := []cli.Model{{ID: "opus", Efforts: Efforts}, {ID: "deepseek-chat"}}
	cases := []struct{ model, asked, def, want string }{
		{"opus", "", "high", "high"},
		{"opus", "max", "high", "max"},
		{"opus", "bogus", "medium", "medium"},
		{"deepseek-chat", "high", "high", ""},
		{"unknown", "", "high", ""},
		{"unknown", "low", "", "low"},
	}
	for _, c := range cases {
		if got := cli.EffortFor(ms, c.model, c.asked, c.def); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

func TestCaps(t *testing.T) {
	a := Adapter{}
	if !slices.Contains(a.Caps().Auth, cli.APIKey) || !slices.Contains(a.Caps().Auth, cli.CLILogin) || a.ID() != "claude" {
		t.Fatal("caps")
	}
}

// V0.108: a title call is one print run with no tools, no MCP servers, no
// settings and no saved session; the system prompt replaces Claude Code's.
func TestPrintArgs(t *testing.T) {
	got := strings.Join(printArgs("claude-haiku-5-5", "", "SYS"), "|")
	want := "-p|--model|claude-haiku-5-5|--system-prompt|SYS|--tools||--strict-mcp-config|--no-session-persistence|--setting-sources||--output-format|json"
	if got != want {
		t.Fatalf("%s\nwant %s", got, want)
	}
}

// V0.108: Print sends the prompt on stdin and returns the answer; a failed
// run returns the end of its stderr.
func TestPrint(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	os.WriteFile(bin, []byte("#!/bin/sh\nread -r line\nif [ \"$line\" = fail ]; then echo 'Not logged in' >&2; exit 1; fi\necho \"title for $line ($CLAUDE_CONFIG_DIR)\"\n"), 0o755)
	l := cli.Launch{Binary: bin, Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "/cfg"}}
	out, err := Adapter{}.Print(context.Background(), l, "SYS", "the login page\nmore")
	if err != nil || out != "title for the login page (/cfg)" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := (Adapter{}).Print(context.Background(), l, "SYS", "fail"); err == nil || !strings.Contains(err.Error(), "Not logged in") {
		t.Fatalf("err %v", err)
	}
}

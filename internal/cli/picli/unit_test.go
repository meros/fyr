package picli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/clikit"
)

func TestToolCallNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		in   map[string]any
		want string
		key  string
		val  any
	}{
		{"bash", map[string]any{"command": "gh pr merge 1"}, "Bash", "command", "gh pr merge 1"},
		{"read", map[string]any{"path": "a.go"}, "Read", "file_path", "a.go"},
		{"write", map[string]any{"path": "a.go", "content": "x"}, "Write", "file_path", "a.go"},
		{"edit", map[string]any{"path": "a.go", "edits": []any{map[string]any{"oldText": "a", "newText": "b"}}}, "Edit", "old_string", "a"},
		{"grep", map[string]any{"pattern": "x", "ignoreCase": true}, "Grep", "-i", true},
		{"find", map[string]any{"pattern": "*.go"}, "Glob", "pattern", "*.go"},
		{"ls", map[string]any{"path": "."}, "LS", "path", "."},
		{"mcp__fyr__ask", map[string]any{"q": 1}, "mcp__fyr__ask", "q", 1},
	} {
		got, in := ToolCall(c.name, c.in)
		if got != c.want || !reflect.DeepEqual(in[c.key], c.val) {
			t.Errorf("ToolCall(%s) = %s %v", c.name, got, in)
		}
	}
	// The call's own input is left as it was.
	in := map[string]any{"path": "a"}
	ToolCall("read", in)
	if in["path"] != "a" {
		t.Fatal("ToolCall changed its input")
	}
}

func TestAsks(t *testing.T) {
	t.Parallel()
	for mode, want := range map[string][]string{
		"":                  nil,
		"auto":              nil,
		"bypassPermissions": nil,
		"acceptEdits":       {"Bash", "mcp__x__y"},
		"default":           {"Bash", "Edit", "Write", "mcp__x__y"},
	} {
		c := &session{spec: spec{PermissionMode: mode, AllowedTools: []string{"mcp__fyr__*"}}}
		var got []string
		for _, tool := range []string{"Bash", "Read", "Edit", "Write", "Grep", "mcp__fyr__ask", "mcp__x__y"} {
			if c.asks(tool) {
				got = append(got, tool)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("mode %q asks for %v, want %v", mode, got, want)
		}
	}
}

func TestEnvAndArgs(t *testing.T) {
	t.Parallel()
	l := cli.Launch{Auth: cli.Auth{Kind: cli.APIKey}, Key: "k", Model: "openrouter/acme/m",
		Endpoint: cli.Endpoint{ModelEnv: map[string]string{ProviderVar: "openrouter"}}}
	env, err := Adapter{}.Env(l)
	if err != nil || !slices.Contains(env, "OPENROUTER_API_KEY=k") || !slices.Contains(env, "PI_PROVIDER=openrouter") {
		t.Fatalf("Env = %v, %v", env, err)
	}
	l.Endpoint.ModelEnv = nil
	l.Model = "acme-cloud/x"
	if env, _ := (Adapter{}).Env(l); !slices.Contains(env, "ACME_CLOUD_API_KEY=k") {
		t.Fatalf("a provider pi names no variable for: %v", env)
	}
	l.Key = ""
	if _, err := (Adapter{}).Env(l); err == nil {
		t.Fatal("an API-key launch without a key started")
	}
	for _, v := range []string{"OPENROUTER_API_KEY", "ANTHROPIC_API_KEY", "PI_CODING_AGENT_DIR", configVar} {
		if !slices.Contains(CredentialVars, v) {
			t.Errorf("%s is inherited from fyrd", v)
		}
	}
	got := strings.Join(Args(cli.Launch{Session: "s", Model: "a/b", Effort: "high"}, dirs{agent: "/A", sessions: "/S"}, "/e.ts"), " ")
	if got != "--mode rpc --agent-dir /A --session-dir /S --session-id s --model a/b --thinking high -e /e.ts" {
		t.Fatalf("Args = %s", got)
	}
}

func TestKeyDirs(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	l := cli.Launch{Dir: "/work/acme", Auth: cli.Auth{Kind: cli.APIKey, ConfigDir: home}, Model: "anthropic/x",
		Endpoint: cli.Endpoint{BaseURL: "https://proxy.example.com/v1"}}
	d, err := prepareDirs(l)
	if err != nil {
		t.Fatal(err)
	}
	defer d.cleanup()
	if d.agent == home || d.sessions != filepath.Join(home, "sessions", "--work-acme--") {
		t.Fatalf("dirs %+v", d)
	}
	b, _ := os.ReadFile(filepath.Join(d.agent, "models.json"))
	if string(b) != `{"providers":{"anthropic":{"baseUrl":"https://proxy.example.com/v1"}}}` {
		t.Fatalf("models.json %s", b)
	}
	d.cleanup()
	if _, err := os.Stat(d.agent); err == nil {
		t.Fatal("the key's folder stayed")
	}
}

func TestSessionsAndLogin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if LoggedIn(cli.Auth{ConfigDir: dir}) {
		t.Fatal("an empty folder is logged in")
	}
	os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{}`), 0o600)
	if LoggedIn(cli.Auth{ConfigDir: dir}) {
		t.Fatal("an empty auth.json is a login")
	}
	os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"anthropic":{"type":"oauth"}}`), 0o600)
	if !LoggedIn(cli.Auth{ConfigDir: dir}) {
		t.Fatal("a login was not seen")
	}
	sd := SessionsDir(cli.Auth{ConfigDir: dir})
	f := filepath.Join(SessionDirFor(sd, "/w/x"), "2026-01-01T00-00-00-000Z_abc.jsonl")
	os.MkdirAll(filepath.Dir(f), 0o700)
	os.WriteFile(f, []byte("{}\n"), 0o600)
	if got := SessionFile(sd, "/w/x", "abc"); got != f {
		t.Fatalf("SessionFile = %q", got)
	}
	if got := SessionFile(sd, "/elsewhere", "abc"); got != f {
		t.Fatalf("SessionFile in another folder = %q", got)
	}
	to := t.TempDir()
	if err := CopySession(f, sd, to, "abc"); err != nil {
		t.Fatal(err)
	}
	if got := SessionFile(to, "/w/x", "abc"); got == "" {
		t.Fatal("the copy is not where a resume looks")
	}
	o := Adapter{}.ParseLogin([]byte("Open this URL to sign in:\n  https://claude.ai/oauth/authorize?code=true&x=1\nComplete login in your browser, or paste the authorization code / redirect URL here:"), false)
	if o.URL != "https://claude.ai/oauth/authorize?code=true&x=1" || !o.Prompt {
		t.Fatalf("ParseLogin = %+v", o)
	}
	spec := Adapter{}.LoginSpecFor(nil, "/p", false, cli.Endpoint{ModelEnv: map[string]string{ProviderVar: "openai-codex"}})
	if strings.Join(spec.Args, " ") != "auth login openai-codex --agent-dir /p" || !spec.Terminal {
		t.Fatalf("LoginSpecFor = %+v", spec)
	}
}

func TestParseModels(t *testing.T) {
	t.Parallel()
	raw := []any{
		map[string]any{"provider": "anthropic", "id": "claude-x", "name": "Claude X", "reasoning": true},
		map[string]any{"provider": "openrouter", "id": "acme/m"},
		map[string]any{"provider": "anthropic", "id": "claude-x"},
	}
	ms := parseModels(raw, "")
	if len(ms) != 2 || ms[0].ID != "anthropic/claude-x" || len(ms[0].Efforts) == 0 || ms[1].ID != "openrouter/acme/m" || ms[1].Efforts != nil {
		t.Fatalf("parseModels = %+v", ms)
	}
	if ms := parseModels(raw, "openrouter"); len(ms) != 1 {
		t.Fatalf("one provider's = %+v", ms)
	}
}

func TestPrompt(t *testing.T) {
	t.Parallel()
	m := prompt([]cli.Msg{{"type": "text", "text": "a"}, {"type": "image", "source": map[string]any{"media_type": "image/png", "data": "Zg=="}}, {"type": "text", "text": "b"}})
	if m["message"] != "a\n\nb" || len(m["images"].([]cli.Msg)) != 1 {
		t.Fatalf("prompt = %v", m)
	}
	if !clikit.IsSlashCommand([]cli.Msg{{"type": "text", "text": " /skill:x"}}) || clikit.IsSlashCommand([]cli.Msg{{"type": "text", "text": "x /y"}}) {
		t.Fatal("slash")
	}
}

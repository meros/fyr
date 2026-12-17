// Package claudecli is the adapter for the plain `claude` CLI (SPEC 0.5
// V0.50): it starts the binary on PATH, never a wrapper, and sets what a
// wrapper used to set (CLAUDE_CONFIG_DIR, ANTHROPIC_BASE_URL, the key, the
// model variables). The protocol is package claude's stream-json client.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/meros/fyr/internal/quota"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/claudecli/streamjson"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/proc"
	"github.com/meros/fyr/internal/runner"
)

// ID is the adapter id providers name.
const ID = "claude"

// Efforts are the levels `claude --effort` takes.
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// Models is the CLI's own list for a Claude login.
var Models = []cli.Model{
	{ID: "claude-opus-5-5", Name: "Opus 5.5", Efforts: Efforts},
	{ID: "claude-sonnet-5-5", Name: "Sonnet 5.5", Efforts: Efforts},
	{ID: "claude-fable-5-2", Name: "Fable 5.2", Efforts: Efforts},
	{ID: "claude-haiku-5-5", Name: "Haiku 5.5"},
}

// Anthropic-compatible endpoints detection knows by their key's name.
const (
	DeepSeekBaseURL   = "https://api.deepseek.com/anthropic"
	OpenRouterBaseURL = "https://openrouter.ai/api"
)

// Adapter runs `claude`.
type Adapter struct{}

func (Adapter) ID() string { return ID }

func (Adapter) DefaultBinary() string    { return "claude" }
func (Adapter) DefaultConfigDir() string { return "~/.claude" }

// FastModel picks a provider's Haiku model for system jobs (V0.115, V0.117).
func (Adapter) FastModel(models []cli.Model, modelEnv map[string]string, isEndpoint bool) string {
	for _, m := range models {
		if strings.Contains(strings.ToLower(m.ID), "haiku") {
			return m.ID
		}
	}
	if m := modelEnv["ANTHROPIC_DEFAULT_HAIKU_MODEL"]; m != "" {
		return m
	}
	if !isEndpoint {
		for _, m := range Models {
			if strings.Contains(strings.ToLower(m.ID), "haiku") {
				return m.ID
			}
		}
	}
	return ""
}

func (Adapter) LoginSpec(base []string, configDir string, token bool) cli.LoginSpec {
	k := LoginFolder
	if token {
		k = LoginToken
	}
	args, term := LoginArgs(k)
	return cli.LoginSpec{
		Binary:    "claude",
		Args:      args,
		Terminal:  term,
		Env:       LoginEnv(base, configDir),
		Throwaway: token,
	}
}

func (Adapter) ParseLogin(buf []byte, done bool) cli.LoginOut {
	o := ParseLogin(buf, done)
	return cli.LoginOut{URL: o.URL, Prompt: o.Prompt, Token: o.Token, Line: o.Line, Retry: o.Retry}
}

func (Adapter) RedactLogin(s string) string { return Redact(s) }

func (Adapter) LoginNeed(configDir string, token bool) string {
	if token {
		return "This account logs in with a token. Press Log in to get one here (Fyr keeps it), or paste a token from `claude setup-token` as its key."
	}
	cmd := "claude"
	if configDir != "" {
		cmd = "CLAUDE_CONFIG_DIR=" + configDir + " claude"
	}
	return "Press Log in to sign in to this account here. Or run `" + cmd + "` in a terminal on this host and type /login."
}

func (Adapter) Caps() cli.Caps {
	return cli.Caps{Auth: []cli.AuthKind{cli.CLILogin, cli.APIKey, cli.NoAuth}, Efforts: Efforts, Models: Models,
		CredentialVars: streamjson.CredentialVars,
		LoginKind:      "claude-account", LoginQuota: quota.KindAnthropic,
		Logins:               &cli.LoginFolders{Folder: ".claude", ID: "claude", Name: "Claude"},
		EndpointNeedsBaseURL: true, EndpointListsModels: true, ListsInDefaultDir: true,
		EnvKeys: []cli.EnvKey{
			{Env: "OPENROUTER_API_KEY", ID: "openrouter", Name: "OpenRouter", BaseURL: OpenRouterBaseURL, Quota: quota.KindOpenRouter},
			{Env: "DEEPSEEK_API_KEY", ID: "deepseek", Name: "DeepSeek", BaseURL: DeepSeekBaseURL, Quota: quota.KindDeepSeek},
		}}
}

// Env applies auth and endpoint:
//   - a config folder → CLAUDE_CONFIG_DIR (its own login and sessions);
//   - api-key with an endpoint → ANTHROPIC_BASE_URL and ANTHROPIC_AUTH_TOKEN,
//     and ANTHROPIC_API_KEY emptied so no other key goes to that endpoint;
//   - api-key without an endpoint → ANTHROPIC_API_KEY (Anthropic's API);
//   - a cli-login with a stored token → CLAUDE_CODE_OAUTH_TOKEN;
//   - the endpoint's model variables.
func (Adapter) Env(l cli.Launch) ([]string, error) {
	env := append([]string{}, l.Env...)
	if d := l.Auth.ConfigDir; d != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+hostfs.ExpandHome(d, ""))
	}
	switch l.Auth.Kind {
	case cli.APIKey:
		if l.Key == "" {
			return nil, fmt.Errorf("no API key")
		}
		if l.Endpoint.BaseURL != "" {
			env = append(env, "ANTHROPIC_BASE_URL="+l.Endpoint.BaseURL, "ANTHROPIC_AUTH_TOKEN="+l.Key, "ANTHROPIC_API_KEY=")
		} else {
			env = append(env, "ANTHROPIC_API_KEY="+l.Key)
		}
	case cli.CLILogin:
		if l.Key != "" {
			env = append(env, "CLAUDE_CODE_OAUTH_TOKEN="+l.Key)
		}
	case cli.NoAuth, "":
	default:
		return nil, fmt.Errorf("claude: unknown auth %q", l.Auth.Kind)
	}
	return append(env, l.Endpoint.Env()...), nil
}

// Args are the flags of a launch (after the protocol flags).
func Args(l cli.Launch) []string {
	args := []string{}
	if l.Model != "" {
		args = append(args, "--model", l.Model)
	}
	if l.Effort != "" {
		args = append(args, "--effort", l.Effort)
	}
	if l.Resume {
		args = append(args, "--resume", l.Session)
	} else {
		args = append(args, "--session-id", l.Session)
	}
	for _, d := range l.AddDirs {
		args = append(args, "--add-dir", d)
	}
	mode := l.PermissionMode
	if mode == "" {
		mode = "auto"
	}
	args = append(args, "--permission-mode", mode)
	if l.MCPConfigFile != "" {
		args = append(args, "--mcp-config", l.MCPConfigFile)
	}
	if len(l.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(l.AllowedTools, ","))
	}
	if len(l.DisallowedTools) > 0 {
		args = append(args, "--disallowedTools", strings.Join(l.DisallowedTools, ","))
	}
	if l.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", l.SystemPrompt)
	}
	return args
}

func (a Adapter) Start(l cli.Launch, h cli.Handlers) (cli.Session, error) {
	env, err := a.Env(l)
	if err != nil {
		return nil, err
	}
	bin := l.Binary
	if bin == "" {
		bin = "claude"
	}
	c, err := streamjson.Start(streamjson.Spec{Binary: bin, Args: Args(l), Dir: l.Dir, Env: env, Unset: l.Unset, Log: l.Log, Cgroup: l.Cgroup, Wrap: l.Wrap,
		Runner: l.Runner, ID: l.ProcID, Key: l.RunnerKey, Meta: l.Meta})
	if err != nil {
		return nil, err
	}
	wire(c, h)
	return newSession(c), nil
}

// PrintArgs are the flags of a one-shot print run (V0.108): no tools, no
// MCP servers, no settings files and no saved session, and system replaces
// Claude Code's system prompt, so the call reads little more than the prompt.
func PrintArgs(model, system string) []string {
	return printArgs(model, "", system)
}

func printArgs(model, effort, system string) []string {
	args := []string{"-p"}
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" {
		args = append(args, "--effort", effort)
	}
	return append(args, "--system-prompt", system, "--tools", "", "--strict-mcp-config", "--no-session-persistence",
		"--setting-sources", "", "--output-format", "json")
}

// Print runs `claude -p` once with the launch's auth and endpoint, in
// l.Dir, and returns its answer. The run prints its result message as JSON
// (V0.usage-jobs: the same message a stream ends a turn with, usage and
// all); l.Result hears it. Output that is not that message is the answer
// as it is.
func (a Adapter) Print(ctx context.Context, l cli.Launch, system, prompt string) (string, error) {
	env, err := a.Env(l)
	if err != nil {
		return "", err
	}
	bin := l.Binary
	if bin == "" {
		bin = "claude"
	}
	cmd := proc.Command(ctx, bin, printArgs(l.Model, l.Effort, system)...)
	cmd.Dir = l.Dir
	cmd.Env = streamjson.Env(env...) // #167, V0.agent-env
	cmd.Stdin = strings.NewReader(prompt)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := cmd.Run()
	res, isResult := printResult(out.Bytes())
	if isResult && l.Result != nil {
		l.Result(resultEvent(res))
	}
	if runErr != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("no answer in time")
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
			if isResult {
				msg, _ = res["result"].(string)
			}
		}
		return "", fmt.Errorf("claude: %s", cli.ErrText(msg, runErr.Error()))
	}
	if !isResult {
		return strings.TrimSpace(out.String()), nil
	}
	text, _ := res["result"].(string)
	if isErr, _ := res["is_error"].(bool); isErr {
		return "", fmt.Errorf("claude: %s", cli.ErrText(strings.TrimSpace(text), "the run failed"))
	}
	return strings.TrimSpace(text), nil
}

// printResult reads `claude -p --output-format json`: one result message.
func printResult(b []byte) (cli.Msg, bool) {
	var m cli.Msg
	if err := json.Unmarshal(bytes.TrimSpace(b), &m); err != nil || m["type"] != "result" {
		return nil, false
	}
	return m, true
}

// Reattach speaks to a process the runner kept across a restart (V0.90).
func (Adapter) Reattach(p runner.Pipe, log io.Writer, h cli.Handlers) (cli.Session, error) {
	c := streamjson.Open(p, log, func(c *streamjson.Client) { wire(c, h) })
	return newSession(c), nil
}

type session struct {
	*streamjson.Client
	events chan cli.Batch
}

// newSession starts translating c's output.
func newSession(c *streamjson.Client) session {
	s := session{Client: c, events: make(chan cli.Batch, 64)}
	go func() {
		defer close(s.events)
		for msg := range c.Out {
			seq, _ := msg[runner.SeqKey].(int64)
			s.events <- cli.Batch{Events: Translate(msg), Seq: seq}
		}
	}()
	return s
}

// V0.background-on-message: the client moves a foreground call to the
// background (background_tasks).
var (
	_ cli.Backgrounder  = session{}
	_ cli.LinkedSession = session{}
)

// Events translates the client's stream-json (decision 0045); it is made
// once per session, when the reader asks.
func (s session) Events() <-chan cli.Batch { return s.events }

// SessionsDir: the auth's config folder, else the daemon's
// CLAUDE_CONFIG_DIR, else ~/.claude.
func (Adapter) SessionsDir(a cli.Auth) string {
	if a.ConfigDir != "" {
		return hostfs.ExpandHome(a.ConfigDir, "")
	}
	if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" {
		return hostfs.ExpandHome(v, "")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude")
}

// LoggedIn: <config>/.credentials.json exists, or on macOS its Keychain item.
func (a Adapter) LoggedIn(au cli.Auth) bool {
	dir := a.SessionsDir(au)
	st, err := os.Stat(filepath.Join(dir, ".credentials.json"))
	return (err == nil && st.Mode().IsRegular()) || hasKeychainLogin(dir)
}

func (Adapter) SessionFile(dir, cwd, sid string) string { return SessionFile(dir, cwd, sid) }

func (Adapter) CopySession(src, fromDir, toDir, sid string) error {
	return CopySession(src, fromDir, toDir, sid)
}

func (Adapter) ExportSession(src, fromDir, sid string, maxBytes int64) ([]byte, error) {
	return ExportSession(src, fromDir, sid, maxBytes)
}

func (Adapter) ImportSession(archive []byte, toDir, targetCwd, sid string, maxBytes int64) error {
	return ImportSession(archive, toDir, targetCwd, sid, maxBytes)
}

var _ cli.SessionArchiver = Adapter{}

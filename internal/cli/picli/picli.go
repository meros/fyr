// Package picli is the adapter for the pi coding agent (`pi`, V0.pi-adapter).
//
// It speaks pi's RPC mode (`pi --mode rpc`): JSON lines of commands on stdin,
// their responses and the session's events on stdout. Pi asks no permission
// and has no hooks a client answers, so Fyr loads its own extension into
// every session (fyr-pi.ts): before a tool call, after it, before the run
// settles and after a compaction it asks Fyr over pi's extension-UI channel,
// and Fyr's gates, approvals and notes work as with the other CLIs.
//
// A pi provider is one pi config folder (`--agent-dir`, ~/.pi/agent by
// default) with the logins pi keeps there, or an API key from Fyr's secret
// store for one of pi's model providers (modelEnv PI_PROVIDER), optionally
// routed through a base URL. Model ids are pi's own, "<provider>/<model>".
// Each wire message used here was proved against `pi 1.8.0`.
package picli

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/fsutil"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/runner"
)

// ID is the adapter id providers name.
const ID = "pi"

// ProviderVar names, in an API-key provider's modelEnv, the pi model
// provider its key is for ("openrouter", "anthropic", …).
const ProviderVar = "PI_PROVIDER"

// configVar names the 0600 file the extension reads its config from.
const configVar = "FYR_PI_CONFIG"

// Efforts are pi's thinking levels Fyr offers (`--thinking`; "off" is no
// effort). Pi clamps a level a model does not take to the nearest it does.
var Efforts = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

// reasoningEfforts are the levels a reasoning model is listed with.
var reasoningEfforts = []string{"minimal", "low", "medium", "high", "xhigh"}

// KeyVars are the variables pi reads a model provider's API key from (pi
// docs/providers.md); a provider not listed reads <PROVIDER>_API_KEY.
var KeyVars = map[string]string{
	"anthropic":                     "ANTHROPIC_API_KEY",
	"ant-ling":                      "ANT_LING_API_KEY",
	"openai":                        "OPENAI_API_KEY",
	"deepseek":                      "DEEPSEEK_API_KEY",
	"nvidia":                        "NVIDIA_API_KEY",
	"google":                        "GEMINI_API_KEY",
	"github-copilot":                "COPILOT_GITHUB_TOKEN",
	"mistral":                       "MISTRAL_API_KEY",
	"groq":                          "GROQ_API_KEY",
	"cerebras":                      "CEREBRAS_API_KEY",
	"xai":                           "XAI_API_KEY",
	"openrouter":                    "OPENROUTER_API_KEY",
	"vercel-ai-gateway":             "AI_GATEWAY_API_KEY",
	"zai":                           "ZAI_API_KEY",
	"opencode":                      "OPENCODE_API_KEY",
	"radius":                        "RADIUS_API_KEY",
	"huggingface":                   "HF_TOKEN",
	"fireworks":                     "FIREWORKS_API_KEY",
	"together":                      "TOGETHER_API_KEY",
	"baseten":                       "BASETEN_API_KEY",
	"kimi-coding":                   "KIMI_API_KEY",
	"minimax":                       "MINIMAX_API_KEY",
	"moonshotai":                    "MOONSHOT_API_KEY",
	"azure":                         "AZURE_OPENAI_API_KEY",
	"xiaomi":                        "XIAOMI_API_KEY",
	"qwen-token-plan-individual":    "QWEN_TOKEN_PLAN_INDIVIDUAL_API_KEY",
	"qwen-token-plan-team":          "QWEN_TOKEN_PLAN_TEAM_API_KEY",
	"meta":                          "META_API_KEY",
	"typesafe":                      "TYPESAFE_API_KEY",
	"zai-coding-cn":                 "ZAI_CODING_CN_API_KEY",
	"minimax-cn":                    "MINIMAX_CN_API_KEY",
	"amazon-bedrock":                "AWS_BEARER_TOKEN_BEDROCK",
	"qwen-token-plan-team-cn":       "QWEN_TOKEN_PLAN_TEAM_CN_API_KEY",
	"qwen-token-plan-individual-cn": "QWEN_TOKEN_PLAN_INDIVIDUAL_CN_API_KEY",
	"xiaomi-token-plan-cn":          "XIAOMI_TOKEN_PLAN_CN_API_KEY",
	"xiaomi-token-plan-ams":         "XIAOMI_TOKEN_PLAN_AMS_API_KEY",
	"xiaomi-token-plan-sgp":         "XIAOMI_TOKEN_PLAN_SGP_API_KEY",
}

// KeyVar is the variable pi reads provider's key from.
func KeyVar(provider string) string {
	if v := KeyVars[provider]; v != "" {
		return v
	}
	up := strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(provider))
	return up + "_API_KEY"
}

// CredentialVars are the variables that name who pi talks to and as whom
// (cli.Caps.CredentialVars): every key variable pi reads, and pi's own
// config folders, so a session never inherits fyrd's.
var CredentialVars = func() []string {
	out := []string{"PI_CODING_AGENT_DIR", "PI_CODING_AGENT_SESSION_DIR", "ANTHROPIC_AUTH_TOKEN", configVar}
	for _, v := range KeyVars {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}()

//go:embed fyr-pi.ts
var extensionSource []byte

// Adapter runs `pi --mode rpc`.
type Adapter struct{}

func (Adapter) ID() string               { return ID }
func (Adapter) DefaultBinary() string    { return "pi" }
func (Adapter) DefaultConfigDir() string { return "~/.pi/agent" }

func (Adapter) Caps() cli.Caps {
	return cli.Caps{
		Auth:           []cli.AuthKind{cli.CLILogin, cli.APIKey, cli.NoAuth},
		Efforts:        Efforts,
		CredentialVars: CredentialVars,
		LoginKind:      "pi-account",
		Logins:         &cli.LoginFolders{Folder: ".pi/agent", ID: "pi", Name: "Pi"},
		// A login lists its models through pi in its own folder.
		ListsInDefaultDir: true,
	}
}

// FastModel picks a provider's fast model for system jobs (titles, setup,
// approval judge): a small model of the provider's list, else its first.
func (Adapter) FastModel(models []cli.Model, _ map[string]string, _ bool) string {
	for _, kw := range []string{"haiku", "flash", "mini", "small", "fast"} {
		for _, m := range models {
			if strings.Contains(strings.ToLower(m.ID), kw) {
				return m.ID
			}
		}
	}
	return ""
}

// AgentDir is the pi config folder of a config dir ("" is ~/.pi/agent).
func AgentDir(configDir string) string {
	if configDir != "" {
		return filepath.Clean(hostfs.ExpandHome(configDir, ""))
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".pi", "agent")
}

// providerOf is the pi model provider of a launch: an API-key provider's
// PI_PROVIDER, else the model id's prefix.
func providerOf(l cli.Launch) string {
	if p := l.Endpoint.ModelEnv[ProviderVar]; p != "" {
		return p
	}
	if p, _, ok := strings.Cut(l.Model, "/"); ok {
		return p
	}
	return ""
}

// Env applies auth and endpoint for pi:
//   - api-key: the key in the variable pi reads for the provider's PI_PROVIDER
//     (or the model's provider);
//   - cli-login / none: nothing; pi reads its own folder's logins;
//   - the endpoint's modelEnv, in sorted order.
func (Adapter) Env(l cli.Launch) ([]string, error) {
	env := append([]string{}, l.Env...)
	switch l.Auth.Kind {
	case cli.APIKey:
		if l.Key == "" {
			return nil, fmt.Errorf("no API key")
		}
		p := providerOf(l)
		if p == "" {
			return nil, fmt.Errorf("pi: the provider names no model provider (%s)", ProviderVar)
		}
		env = append(env, KeyVar(p)+"="+l.Key)
	case cli.CLILogin, cli.NoAuth, "":
	default:
		return nil, fmt.Errorf("pi: unknown auth %q", l.Auth.Kind)
	}
	return append(env, l.Endpoint.Env()...), nil
}

// dirs are where a launch's pi keeps its config and its sessions. A login
// (or no auth) runs in its folder. An API-key provider runs in a private
// folder Fyr makes for the launch, so the owner's logins and settings never
// mix with the key; its sessions still go where the folder's would, so a
// resume finds them. cleanup removes what Fyr made.
type dirs struct {
	agent, sessions string
	cleanup         func()
}

func prepareDirs(l cli.Launch) (dirs, error) {
	d := dirs{agent: AgentDir(l.Auth.ConfigDir), cleanup: func() {}}
	if l.Auth.Kind != cli.APIKey {
		return d, nil
	}
	d.sessions = SessionDirFor(filepath.Join(d.agent, "sessions"), l.Dir)
	tmp, err := os.MkdirTemp("", "fyr-pi-key-")
	if err != nil {
		return d, fmt.Errorf("pi config dir: %w", err)
	}
	d.agent, d.cleanup = tmp, func() { os.RemoveAll(tmp) }
	if u := l.Endpoint.BaseURL; u != "" {
		// Route the provider through the base URL; its models and auth stay
		// pi's (pi docs/models.md).
		b, _ := json.Marshal(map[string]any{"providers": map[string]any{providerOf(l): map[string]any{"baseUrl": u}}})
		if err := fsutil.WriteAtomic(filepath.Join(tmp, "models.json"), b, 0o600); err != nil {
			d.cleanup()
			return d, fmt.Errorf("pi models.json: %w", err)
		}
	}
	return d, nil
}

// Args are the `pi` flags for an RPC session launch.
func Args(l cli.Launch, d dirs, ext string) []string {
	args := []string{"--mode", "rpc", "--agent-dir", d.agent}
	if d.sessions != "" {
		args = append(args, "--session-dir", d.sessions)
	}
	if l.Session != "" {
		args = append(args, "--session-id", l.Session)
	} else {
		args = append(args, "--no-session")
	}
	if l.Model != "" {
		args = append(args, "--model", l.Model)
	}
	if l.Effort != "" {
		args = append(args, "--thinking", l.Effort)
	}
	if ext != "" {
		args = append(args, "-e", ext)
	}
	return args
}

// Start launches a `pi --mode rpc` session process.
func (a Adapter) Start(l cli.Launch, h cli.Handlers) (cli.Session, error) {
	return a.start(l, h)
}

// start launches pi; a print run (system set, even to "") has no tools and
// system as its whole prompt.
func (a Adapter) start(l cli.Launch, h cli.Handlers, print ...string) (cli.Session, error) {
	env, err := a.Env(l)
	if err != nil {
		return nil, err
	}
	d, err := prepareDirs(l)
	if err != nil {
		return nil, err
	}
	cleanup := d.cleanup
	ext, err := writeExtension()
	if err != nil {
		cleanup()
		return nil, err
	}
	cfg, err := extensionConfig(l)
	if err != nil {
		cleanup()
		return nil, err
	}
	cfgPath, err := writeConfig(cfg)
	if err != nil {
		cleanup()
		return nil, err
	}
	prev := cleanup
	cleanup = func() { os.Remove(cfgPath); prev() }
	env = append(env, configVar+"="+cfgPath)
	args := Args(l, d, ext)
	if len(print) > 0 {
		args = append(args, "--no-tools", "--no-mcp", "--no-skills", "--no-context-files", "--no-prompt-templates")
		if print[0] != "" {
			args = append(args, "--system-prompt", print[0])
		}
	}
	bin := l.Binary
	if bin == "" {
		bin = "pi"
	}
	drop := slices.Concat(CredentialVars, l.Unset)
	full := launchenv.AgentEnv(drop, env...) // #167, V0.review-hangs (1), V0.agent-folder-env
	p, err := runner.Start(l.Runner, runner.Spawn{ID: l.ProcID, Key: l.RunnerKey, Binary: bin, Args: args, Dir: l.Dir,
		Env: full, Cgroup: l.Cgroup, Meta: l.Meta}, l.Wrap)
	if err != nil {
		cleanup()
		return nil, err
	}
	login := ""
	if l.Auth.Kind == cli.CLILogin {
		login = d.agent // V0.pi-account-plans: the folder an ended sign-in marks
	}
	return open(p, spec{Log: l.Log, Model: l.Model, Session: l.Session, PermissionMode: l.PermissionMode,
		AllowedTools: l.AllowedTools, Cleanup: cleanup, LoginDir: login}, h, false), nil
}

// extensionConfig is what Fyr's extension reads at start: Fyr's MCP server
// (from the launch's 0600 MCP config file) and the appended system prompt.
func extensionConfig(l cli.Launch) (map[string]any, error) {
	cfg := map[string]any{}
	if l.MCPConfigFile != "" {
		b, err := os.ReadFile(l.MCPConfigFile)
		if err != nil {
			return nil, err
		}
		var raw struct {
			MCPServers map[string]map[string]any `json:"mcpServers"`
		}
		if err := json.Unmarshal(b, &raw); err != nil {
			return nil, fmt.Errorf("mcp config: %w", err)
		}
		servers := map[string]any{}
		for name, s := range raw.MCPServers {
			out := map[string]any{}
			for _, k := range []string{"url", "headers", "command", "args", "env"} {
				if v, ok := s[k]; ok {
					out[k] = v
				}
			}
			servers[name] = out
		}
		cfg["mcpServers"] = servers
	}
	if l.SystemPrompt != "" {
		cfg["systemPrompt"] = l.SystemPrompt
	}
	if len(l.DisallowedTools) > 0 {
		cfg["disallowed"] = l.DisallowedTools
	}
	return cfg, nil
}

// writeConfig writes the extension's config to a private 0600 file the
// extension removes once read.
func writeConfig(cfg map[string]any) (string, error) {
	b, _ := json.Marshal(cfg)
	f, err := os.CreateTemp("", "fyr-pi-*.json")
	if err != nil {
		return "", fmt.Errorf("pi config: %w", err)
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	if _, err := f.Write(b); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// writeExtension writes Fyr's extension where pi can load it: one file per
// content, so a running session keeps the one it loaded.
func writeExtension() (string, error) {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("fyr-pi-%d", os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("pi extension: %w", err)
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || st.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("pi extension: %s is not a private folder", dir)
	}
	path := filepath.Join(dir, fmt.Sprintf("fyr-pi-%08x.ts", fnv32(extensionSource)))
	if b, err := os.ReadFile(path); err == nil && string(b) == string(extensionSource) {
		return path, nil
	}
	if err := fsutil.WriteAtomic(path, extensionSource, 0o600); err != nil {
		return "", fmt.Errorf("pi extension: %w", err)
	}
	return path, nil
}

func fnv32(b []byte) uint32 {
	h := uint32(2166136261)
	for _, c := range b {
		h ^= uint32(c)
		h *= 16777619
	}
	return h
}

// Reattach speaks RPC over a runner pipe kept across a restart of fyrd (V0.90).
func (Adapter) Reattach(p runner.Pipe, log io.Writer, h cli.Handlers) (cli.Session, error) {
	return open(p, spec{Log: log}, h, true), nil
}

// ReattachSession is Reattach with the thread's known state (V0.90).
func (Adapter) ReattachSession(p runner.Pipe, st cli.ReattachState, log io.Writer, h cli.Handlers) (cli.Session, error) {
	return open(p, spec{Log: log, Session: st.SessionID, Model: st.Model, Running: st.Running,
		Queued: st.Queued, AllowedTools: st.AllowedTools}, h, true), nil
}

// Print runs one prompt in an ephemeral session with no tools, no MCP and
// no saved session; system replaces pi's prompt. The prompt travels on
// stdin.
func (a Adapter) Print(ctx context.Context, l cli.Launch, system, prompt string) (string, error) {
	onResult := l.Result
	l.Result, l.MCPConfigFile, l.AllowedTools, l.Session, l.Resume, l.Runner = nil, "", nil, "", false, nil
	l.SystemPrompt = ""
	if l.Dir == "" {
		l.Dir = os.TempDir()
	}
	deny := cli.Handlers{Permission: func(cli.PermissionRequest) cli.PermissionReply {
		return cli.Deny("Tools are disabled for this call.")
	}}
	sess, err := a.start(l, deny, system)
	if err != nil {
		return "", err
	}
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()
	if _, err := sess.Initialize(ctx, cli.Checkpoints{}); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("no answer in time")
		}
		return "", fmt.Errorf("pi: %v", err)
	}
	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": prompt}}, "print"); err != nil {
		return "", fmt.Errorf("pi: %v", err)
	}
	for {
		select {
		case b, ok := <-sess.Events():
			if !ok {
				if serr := sess.Err(); serr != nil {
					return "", fmt.Errorf("pi: %s", cli.ErrText(serr.Error(), "unknown error"))
				}
				return "", fmt.Errorf("pi: ended without a response")
			}
			for _, ev := range b.Events {
				if e, ok := ev.(cli.TurnEnded); ok {
					if onResult != nil {
						onResult(e) // V0.usage-jobs
					}
					if e.IsError {
						return "", fmt.Errorf("pi: %s", cli.ErrText(e.Text, "unknown error"))
					}
					return strings.TrimSpace(e.Text), nil
				}
			}
		case <-ctx.Done():
			return "", fmt.Errorf("no answer in time")
		}
	}
}

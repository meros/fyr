// Package cli is what Fyr needs from an agent CLI (SPEC 0.5 V0.50, decision
// 0015): an Adapter launches a session process with a provider's auth and
// endpoint, speaks its protocol, says where its sessions live (handover
// rung 1) and what it can do. Adapters (claudecli, agycli, picli) sit behind this
// package boundary as independent siblings, not special cases; claudecli is
// the default (adapters.Default).
//
// Fyr observes a session through its own events (events.go, decision 0045);
// each adapter translates its protocol into them.
//
// The adapter rule. A new agent CLI is one package that implements Adapter
// and is listed in package adapters; nothing outside them names the CLI.
// Every Adapter answers Defaults, Loginer, ModelLister, Printer and
// Reattacher; the rest (Prober, SessionArchiver, MCPManager,
// EndpointLoginer, Backgrounder) are optional and asked for by a type
// assertion. Fyr speaks one tool vocabulary to every CLI: its own MCP tools
// keep their mcp__fyr__<name> names and the CLI's built-in tools keep
// Claude Code's names (Bash, Read, Edit, Write, ...). An adapter whose CLI
// calls them otherwise translates into that vocabulary on the way in and
// out of it, so allowlists, permission modes and the tool gate read the
// same names for every CLI. A launch runs BinaryOf(l.Binary, a): the
// adapter's binary unless a test or wrapper overrides it.
package cli

import (
	"context"
	"errors"
	"io"
	"maps"
	"slices"

	"github.com/meros/fyr/internal/runner"
)

// Msg is one protocol message.
type Msg = map[string]any

// AuthKind is how a provider proves who it is.
type AuthKind string

const (
	// CLILogin: the CLI keeps its own login in a config folder.
	CLILogin AuthKind = "cli-login"
	// APIKey: a key from Fyr's secret store.
	APIKey AuthKind = "api-key"
	// NoAuth: nothing to apply.
	NoAuth AuthKind = "none"
)

// Auth is data the adapter applies; it never holds a secret value.
type Auth struct {
	Kind AuthKind `json:"kind"`
	// ConfigDir: where the CLI keeps its login and sessions; "" is the
	// CLI's default (~/.claude). cli-login, optional for api-key.
	ConfigDir string `json:"configDir,omitempty"`
	// Secret: the name in the secret store (api-key; a cli-login may carry
	// a login token instead of a stored login).
	Secret string `json:"secret,omitempty"`
}

// Endpoint is where an api-key provider sends its requests.
type Endpoint struct {
	BaseURL string `json:"baseURL,omitempty"`
	// ModelEnv: non-secret variables naming models for the CLI's internal
	// roles, e.g. ANTHROPIC_DEFAULT_HAIKU_MODEL.
	ModelEnv map[string]string `json:"modelEnv,omitempty"`
}

// Env is ModelEnv as KEY=VALUE, sorted by name: a launch's environment
// is the same for the same endpoint.
func (e Endpoint) Env() []string {
	out := make([]string, 0, len(e.ModelEnv))
	for _, k := range slices.Sorted(maps.Keys(e.ModelEnv)) {
		out = append(out, k+"="+e.ModelEnv[k])
	}
	return out
}

// Model is one model a provider offers, with what it supports.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// Efforts are the effort levels the model takes, empty when it has none.
	Efforts []string `json:"efforts,omitempty"`
}

// Caps is what an adapter can do.
type Caps struct {
	Auth []AuthKind `json:"auth"`
	// Efforts the CLI takes at all (a model narrows them).
	Efforts []string `json:"efforts,omitempty"`
	// Models: the CLI's own list for a login (an endpoint lists its own).
	Models []Model `json:"models,omitempty"`
	// CredentialVars are the variables that name who the CLI talks to and
	// as whom. The adapter sets every one the provider needs (V0.50 (2));
	// a process must not inherit a stale one from whatever started fyrd,
	// which would point the agent at that endpoint (or that key) instead
	// (V0.agent-env, V0.review-hangs (1)). Every launch of the CLI (session,
	// print, model list, login) starts from launchenv.AgentEnv with them. A
	// profile's own env still sets them, so a legacy profile keeps working.
	CredentialVars []string `json:"-"`

	// What the provider registry asks of a CLI (V0.cli-caps): it names no
	// CLI, it reads these.

	// LoginKind is the UI's kind for a cli-login provider on this CLI
	// ("claude-account"); the web's kind strings never change.
	LoginKind string `json:"-"`
	// LoginQuota is the quota kind a cli-login reads its allowance with; ""
	// is none.
	LoginQuota string `json:"-"`
	// Logins says where this CLI's logins are found on a host; nil finds none.
	Logins *LoginFolders `json:"-"`
	// EndpointNeedsBaseURL: a new api-key provider must name a base URL.
	EndpointNeedsBaseURL bool `json:"-"`
	// EndpointListsModels: an api-key provider with a base URL lists its
	// models at the endpoint's Anthropic-compatible /v1/models, not through
	// the CLI.
	EndpointListsModels bool `json:"-"`
	// EndpointUsesModels: the CLI's own Models (names, efforts) apply to an
	// api-key provider too, and a new one starts with them.
	EndpointUsesModels bool `json:"-"`
	// ListsInDefaultDir: a login's model listing runs in the CLI's default
	// config folder when the provider names none (else the CLI picks).
	ListsInDefaultDir bool `json:"-"`
	// EnvKeys are endpoint keys detection looks for in fyrd's environment.
	EnvKeys []EnvKey `json:"-"`
}

// LoginFolders: a CLI's logins are folders in the home, the default one
// (Folder, provider ID and Name) and others named Folder-<suffix> (provider
// <ID>-<suffix>, "<Name> (<suffix>)").
type LoginFolders struct {
	Folder, ID, Name string
}

// EnvKey is an endpoint key in fyrd's environment detection offers to import.
type EnvKey struct {
	Env, ID, Name string
	BaseURL       string // "" is the CLI's own endpoint
	Quota         string // the quota kind; "" is none
}

// Launch is everything one session process starts with. Key is the
// resolved secret; it goes only into the process environment.
type Launch struct {
	Binary   string // override of the adapter's binary (tests); "" is the default
	Dir      string
	Auth     Auth
	Key      string
	Endpoint Endpoint
	Env      []string // extra KEY=VALUE (legacy profiles, folder direnv, job limits)
	// Unset are variable names dropped from fyrd's environment before Env is
	// added (V0.agent-folder-env: variables unset by the folder's .envrc).
	Unset []string

	Model, Effort  string
	Session        string
	Resume         bool
	AddDirs        []string
	PermissionMode string
	SystemPrompt   string // appended
	MCPConfigFile  string // a 0600 file with the JSON for Fyr's MCP server (V0.129); "" for none
	AllowedTools   []string
	// DisallowedTools are the CLI's own tools the session may not use
	// (V0.wakeups-via-watch: its timers, which die with the process).
	DisallowedTools []string
	Log             io.Writer
	// Cgroup: the thread's cgroup directory (V0.80); "" is the daemon's.
	Cgroup string
	// Wrap: the command line that starts the CLI in the thread's scope
	// (V0.agents-unit); nil for none.
	Wrap []string
	// Runner, when set, starts the process in the launcher's runner, so it
	// outlives fyrd (V0.90); ProcID names it there and Meta is fyrd's
	// note about it, given back after a restart.
	Runner *runner.Client
	ProcID string
	// RunnerKey: the runner keeps one live process per key (the thread id).
	RunnerKey string
	Meta      []byte
	// Result, when set, hears how a Print run ended, with its usage
	// (V0.usage-jobs); Print calls it before it returns, also when the run
	// failed.
	Result func(TurnEnded)
}

// Session is one running CLI process.
type Session interface {
	// Events are what the process reported, one batch per line it wrote;
	// the channel closes when the process output ends (decision 0045).
	Events() <-chan Batch
	Done() <-chan struct{}
	Err() error
	// Initialize starts the session with the checkpoints Fyr wants; the
	// answer is the CLI's own (its commands, for one).
	Initialize(ctx context.Context, cp Checkpoints) (Msg, error)
	SendUser(content []Msg, uuid string) error
	Interrupt(ctx context.Context) error
	SetModel(ctx context.Context, model string) error
	CancelMessage(ctx context.Context, uuid string) (bool, error)
	Close() error
	Kill()
}

// Backgrounder is a Session whose CLI can move a running foreground tool
// call to the background without stopping it, so a message reaches the
// agent at once (V0.background-on-message). CanBackground: the CLI said it
// can; Background answers false when the CLI found no such call.
type Backgrounder interface {
	CanBackground() bool
	Background(ctx context.Context, toolUseID string) (bool, error)
}

// LinkedSession is a Session backed by a runner.Link (every real CLI session):
// it exposes the underlying process pipe (for runner detach and forget), runner
// line sequence acking (V0.90), and process PID (V0.164, V0.176).
type LinkedSession interface {
	Pipe() runner.Pipe
	HandledSeq(seq int64)
	Pid() int
}

// Reattacher speaks to a process the runner kept across a restart of fyrd
// (V0.90). state is what fyrd knows of the thread's session; an adapter
// whose protocol carries it all (claude's stream-json) ignores it.
type Reattacher interface {
	Reattach(p runner.Pipe, state ReattachState, log io.Writer, h Handlers) (Session, error)
}

// QueuedMessage is a user message waiting in an adapter's queue across a
// restart of fyrd (V0.90, V0.agy-reattach-queue).
type QueuedMessage struct {
	ID      string
	Content []Msg
}

// ReattachState is what fyrd knows about a thread's kept session when
// reattaching after a restart (V0.90, V0.agy-reattach-queue).
type ReattachState struct {
	SessionID string
	Model     string
	Running   bool
	// Unsolicited is true when Running is a reactive-wakeup turn that the CLI
	// started without a session/prompt RPC (V0.agy-reattach-settle).
	Unsolicited bool
	Queued      []QueuedMessage
	// Reads is what the session said when it started (decision 0048): a
	// reattached ACP session does not shake hands again, so it learns from
	// the thread whether it steers (V0.agy-prompt-steer).
	Reads Reads
	// AllowedTools are the launch's AllowedTools: the tools the adapter
	// answers itself instead of asking. They are not part of the ACP
	// handshake, so an adapter that reattaches without them asks the owner
	// for calls the process had never asked about (V0.agy-reattach-allowlist).
	AllowedTools []string
	// DisallowedTools are the launch's DisallowedTools, likewise.
	DisallowedTools []string
	// MCPServers are the launch's MCPServers: an ACP adapter tells an eager
	// `mcp_<server>_<tool>` name apart from a flatter name by them, and
	// without them it guesses (V0.agy-reattach-allowlist).
	MCPServers []Msg
	// ConfigDir is the provider's auth config folder (e.g. ~/.gemini), so a
	// reattached adapter can locate its session transcripts (V0.agy-subagents).
	ConfigDir string
	// Tasks are the thread's running background tasks/subagents at reattach
	// time, so an adapter that tracks subagents across turns can resume
	// watching them after a restart (V0.agy-subagents).
	Tasks []Task
}

// Listing is what a CLI reported when asked for its models (V0.120): the
// catalog to keep, the ids the CLI itself named, and an optional note when
// the answer fell back to Fyr's known list.
type Listing struct {
	Models   []Model
	Reported []string
	Note     string
}

// ModelLister is an adapter that can ask its CLI which models it offers.
type ModelLister interface {
	ListModels(ctx context.Context, l Launch) (Listing, error)
}

// LoginSpec says how to run an interactive CLI login through Fyr (V0.53).
type LoginSpec struct {
	Binary    string   // CLI binary name when no test override is set
	Args      []string // command arguments
	Terminal  bool     // needs a pseudo-terminal
	Env       []string // full scrubbed process environment
	Throwaway bool     // run in a private temp folder and store the printed token
}

// LoginOut is what Fyr reads from a login process's output so far (V0.53).
type LoginOut struct {
	URL    string // sign-in link to show the owner
	Prompt bool   // waiting for pasted code
	Token  string // printed long-lived token, if any (Throwaway logins)
	Line   string // last redacted error line worth showing
	Retry  bool   // terminal waits for Enter to retry
}

// Loginer is an adapter that supports signing in through Fyr's Settings UI.
type Loginer interface {
	LoginSpec(base []string, configDir string, token bool) LoginSpec
	ParseLogin(buf []byte, done bool) LoginOut
	RedactLogin(s string) string
	LoginNeed(configDir string, token bool) string
}

// EndpointLoginer is a Loginer whose login depends on the provider's
// endpoint settings: pi signs in to one of its many model providers, named in
// the provider's modelEnv (V0.pi-adapter). Fyr calls these instead of
// LoginSpec and LoginNeed when an adapter has them.
type EndpointLoginer interface {
	LoginSpecFor(base []string, configDir string, token bool, e Endpoint) LoginSpec
	LoginNeedFor(configDir string, token bool, e Endpoint) string
}

// Defaults lets an adapter declare its binary name, default config folder
// (tilde form, e.g. "~/.claude" or "~/.gemini"), and fast system-agent model
// (e.g. Haiku for Claude, Flash for Antigravity).
type Defaults interface {
	DefaultBinary() string
	DefaultConfigDir() string
	FastModel(models []Model, modelEnv map[string]string, isEndpoint bool) string
}

// BinaryOf is the binary a launch runs: its override (tests, a wrapper), else
// the adapter's own.
func BinaryOf(override string, d Defaults) string {
	if override != "" {
		return override
	}
	return d.DefaultBinary()
}

// Adapter is one agent CLI. Every adapter has these capabilities; the
// optional ones (Prober, SessionArchiver, MCPManager, EndpointLoginer,
// Backgrounder on a Session) stay separate interfaces a caller asks for.
type Adapter interface {
	Defaults
	Loginer
	ModelLister
	Printer
	Reattacher

	ID() string
	Caps() Caps
	// Env is the environment the auth and endpoint add (pure; tested).
	Env(l Launch) ([]string, error)
	Start(l Launch, h Handlers) (Session, error)
	// SessionsDir is where the CLI keeps sessions for this auth.
	SessionsDir(a Auth) string
	// SessionFile finds a session's transcript in a sessions dir, or "".
	SessionFile(dir, cwd, session string) string
	// LoggedIn reports whether the CLI has its own login for this auth
	// (it checks that the login exists; it never reads a token).
	LoggedIn(a Auth) bool
	// CopySession copies a session between two sessions dirs.
	CopySession(src, fromDir, toDir, session string) error
}

// Printer is an adapter that answers one prompt with no tools and no saved
// session (V0.108: the title call). The prompt goes on stdin; system
// replaces the CLI's own system prompt.
type Printer interface {
	Print(ctx context.Context, l Launch, system, prompt string) (string, error)
}

// SessionArchiver is an adapter that can move a session to another host
// (cross-host handover rung 1, decision 0039): ExportSession packs session
// sid (its transcript src, under the sessions folder fromDir) into an archive
// of at most maxBytes; ImportSession unpacks one under toDir so a resume in
// targetCwd finds it. A session over maxBytes is ErrSessionTooLarge.
type SessionArchiver interface {
	ExportSession(src, fromDir, sid string, maxBytes int64) ([]byte, error)
	ImportSession(archive []byte, toDir, targetCwd, sid string, maxBytes int64) error
}

// ErrSessionTooLarge: a session archive exceeds the transfer cap; the
// handover falls back to rung 2 (decision 0039, V0.trans-host-handover).
var ErrSessionTooLarge = errors.New("session transcript is too large to transfer")

// EffortFor is the effort to pass for a model: the asked one when the
// model takes it, else the first default that it takes, else none. A
// model the list does not know takes no effort unless one is asked.
func EffortFor(models []Model, model, asked string, defaults ...string) string {
	for _, m := range models {
		if m.ID != model {
			continue
		}
		for _, want := range append([]string{asked}, defaults...) {
			for _, e := range m.Efforts {
				if want != "" && e == want {
					return e
				}
			}
		}
		return ""
	}
	return asked
}

// Prober runs a one-shot request with the launch's appended prompt, MCP
// config and tool lists, and returns its result message, so Fyr can
// measure what its prompt and tools add to a request (V0.usage-overhead).
type Prober interface {
	Probe(ctx context.Context, l Launch, prompt string) (TurnEnded, error)
}

// V0.provider-mcp: the MCP servers a provider's CLI keeps in its own config,
// which every session on that provider starts with. An adapter whose CLI
// manages them implements MCPManager; Settings shows the section only then.

// MCP scopes: where a server is configured.
const (
	MCPUser      = "user"      // the CLI's user config: Fyr can add and remove it
	MCPLocal     = "local"     // a project's private entry
	MCPProject   = "project"   // a project's shared .mcp.json
	MCPPlugin    = "plugin"    // a plugin brings it; the plugin removes it
	MCPConnector = "connector" // a connector of the account (claude.ai)
	MCPOther     = "other"     // anything else (dynamic, managed)
)

// MCPStatus is a server's state as the CLI's health check found it.
type MCPStatus string

// MCP statuses.
const (
	MCPConnected MCPStatus = "connected"
	MCPNeedsAuth MCPStatus = "needs-auth"
	MCPFailed    MCPStatus = "failed"
	MCPPending   MCPStatus = "pending" // a project server not approved yet
	MCPUnknown   MCPStatus = "unknown"
)

// MCPServer is one server as clients see it: never a header or env value.
type MCPServer struct {
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	Transport string `json:"transport"` // stdio, http, sse
	// Target is the URL or the command line, with secret-looking parts
	// redacted.
	Target string    `json:"target,omitempty"`
	Status MCPStatus `json:"status"`
	Reason string    `json:"reason,omitempty"` // why it failed, redacted
	// Headers and Env are the names only, for a server Fyr can read.
	Headers []string `json:"headers,omitempty"`
	Env     []string `json:"env,omitempty"`
}

// MCPAdd is a server the owner adds. Header and env values are secrets:
// they reach the CLI on stdin only.
type MCPAdd struct {
	Name      string
	Transport string // stdio, http, sse
	URL       string
	Command   string
	Args      []string
	Headers   map[string]string
	Env       map[string]string
}

// MCPOp is one MCP command: list, add, remove, login or logout.
type MCPOp struct {
	Kind  string
	Name  string
	Scope string
	Add   *MCPAdd
}

// MCPRun is how to run one MCP command of the CLI.
type MCPRun struct {
	Binary   string
	Args     []string
	Env      []string
	Stdin    string // what goes on stdin (the server's JSON for add)
	Terminal bool   // needs a pseudo-terminal (login)
}

// MCPManager is an adapter whose CLI keeps MCP servers per config.
type MCPManager interface {
	// MCPCommand is how to run op for a provider launched as l, starting
	// from the environment base: the same config folder and account as its
	// sessions, so the command sees and changes what they use.
	MCPCommand(base []string, l Launch, op MCPOp) (MCPRun, error)
	// ParseMCPList reads the list command's output; userConfig is the
	// CLI's user config file (its scope and details), "" for none.
	ParseMCPList(out []byte, userConfig []byte) []MCPServer
	// MCPConfigFile is the user config file the commands of l read.
	MCPConfigFile(l Launch, home string) string
	// ParseMCPLogin reads a server sign-in's output so far.
	ParseMCPLogin(buf []byte, done bool) LoginOut
	// RedactMCP removes secrets from a line meant for a person or a log.
	RedactMCP(s string) string
}

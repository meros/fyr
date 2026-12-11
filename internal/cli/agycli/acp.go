package agycli

import (
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/runner"
)

type acpSpec struct {
	Binary              string
	Args                []string
	Dir                 string
	Env                 []string
	Unset               []string
	Log                 io.Writer
	Cgroup              string
	Wrap                []string
	Runner              *runner.Client
	ID                  string
	Key                 string
	Meta                []byte
	SessionID           string
	Resume              bool
	Model               string
	Effort              string
	PermissionMode      string
	SystemPrompt        string
	AddDirs             []string
	MCPServers          []cli.Msg
	AllowedTools        []string
	DisallowedTools     []string
	AppDataDir          string
	Cleanup             func()
	ReattachRunning     bool
	ReattachUnsolicited bool
	ReattachQueued      []cli.QueuedMessage
	ReattachTasks       []cli.Task
	// Steers: the agent reads a session/prompt sent during a turn as a steer
	// (V0.agy-prompt-steer); Initialize learns it from the agent's version,
	// a reattach from the thread.
	Steers               bool
	SettleDelay          time.Duration
	SubagentPollInterval time.Duration
}

type acpSession struct {
	// Link writes and logs lines and keeps the runner's ack state (V0.90),
	// as for the claude client.
	*runner.Link
	spec    acpSpec
	h       cli.Handlers
	cleanup func()

	pmu     sync.Mutex
	pending map[string]pendingReq
	seq     atomic.Int64

	// Session + turn + prompt queue state.
	// Lock order: emitMu -> mu (never mu -> emitMu).
	emitMu sync.Mutex
	mu     sync.Mutex
	// promptMu orders the writes of session/prompt with their numbers
	// (V0.agy-prompt-steer). Lock order: promptMu -> mu.
	promptMu        sync.Mutex
	sessionID       string
	currentModel    string
	currentEffort   string
	configOptions   []cli.Msg
	availableModels []availModel
	availableModes  map[string]bool
	commands        []cli.Msg
	mcpNames        []string
	initEmitted     bool
	turnRunning     bool
	queue           []queuedPrompt
	inputClosed     bool
	killed          bool
	textBuf         strings.Builder
	turnText        strings.Builder
	emittedTools    map[string]bool
	finishedTools   map[string]bool
	rawNames        map[string]string
	toolNames       map[string]string
	toolDescs       map[string]bgTool
	bgTools         map[string]bgTool
	openPerms       map[string]bool
	reattachActive  bool

	// Steering (V0.agy-prompt-steer): a message sent during a turn goes out
	// as another session/prompt. The agent answers the open prompt end_turn
	// at once and carries the turn on under the new one, so only the newest
	// prompt's answer ends the turn. promptGen numbers the prompts, newest
	// is the one that ends it, answers brings each prompt's answer to the
	// worker, turnCommands are the messages the turn took, accepted the
	// steers the agent has not read yet (it reads one when the step it is
	// on ends: the output after the next usage_update, or its next output
	// when it was between steps), and stepEnded says such a step end came.
	steers       bool
	promptGen    uint64
	newest       uint64
	answers      chan promptAnswer
	turnCommands []string
	accepted     []string
	stepEnded    bool
	// betweenSteps: the model's last step ended (usage_update) and it has
	// written nothing since; it waits on its tools. A steer then is read by
	// its next output (V0.agy-steer-read-idle).
	betweenSteps bool
	turnStart    time.Time

	// Subagent tracking and live transcript tailing (V0.agy-subagents).
	appDataDir      string
	subMeta         map[string]subLaunchMeta
	subToolArgs     map[string]map[string]any
	subagents       map[string]*acpSubagent
	subOrder        []string
	subByConv       map[string]*acpSubagent
	seenConvIDs     map[string]bool
	parentOffset    int64
	parentScanned   bool
	parentPending   []parentPendingCall
	reattachMode    bool
	subPollInterval time.Duration
	subCh           chan struct{}
	subWatchDone    chan struct{}

	// Unsolicited (reactive-wakeup) turn tracking and settle timer state
	// (V0.agy-reactive-wakeup).
	unsolicitedActive      bool
	unsolicitedInterrupted bool
	settleDelay            time.Duration
	settleArmed            bool
	settleGen              uint64
	settleDeadline         time.Time

	qCh        chan struct{}
	readDone   chan struct{}
	workerDone chan struct{}
	out        chan cli.Batch
	done       chan struct{}
	err        error
}

func startACP(s acpSpec, h cli.Handlers) (*acpSession, error) {
	drop := slices.Concat(CredentialVars, s.Unset)
	env := launchenv.AgentEnv(drop, s.Env...) // #167, V0.review-hangs (1), V0.agent-folder-env
	p, err := runner.Start(s.Runner, runner.Spawn{ID: s.ID, Key: s.Key, Binary: s.Binary, Args: s.Args, Dir: s.Dir,
		Env: env, Cgroup: s.Cgroup, Meta: s.Meta}, s.Wrap)
	if err != nil {
		return nil, err
	}
	return openACP(p, s, h, false), nil
}

func openACP(p runner.Pipe, s acpSpec, h cli.Handlers, reattached bool) *acpSession {
	var mcpNames []string
	for _, m := range s.MCPServers {
		if n, _ := m["name"].(string); n != "" {
			mcpNames = append(mcpNames, n)
		}
	}
	var queue []queuedPrompt
	for _, q := range s.ReattachQueued {
		queue = append(queue, queuedPrompt{uuid: q.ID, content: q.Content})
	}
	settleDelay := s.SettleDelay
	if settleDelay <= 0 {
		settleDelay = defaultUnsolicitedSettle
	}
	subPoll := s.SubagentPollInterval
	if subPoll <= 0 {
		subPoll = defaultSubagentPoll
	}
	c := &acpSession{
		Link:              runner.NewLink(p, s.Log),
		spec:              s,
		h:                 h,
		cleanup:           s.Cleanup,
		pending:           map[string]pendingReq{},
		sessionID:         s.SessionID,
		currentModel:      s.Model,
		currentEffort:     s.Effort,
		mcpNames:          mcpNames,
		initEmitted:       reattached && s.SessionID != "",
		queue:             queue,
		emittedTools:      map[string]bool{},
		finishedTools:     map[string]bool{},
		rawNames:          map[string]string{},
		toolNames:         map[string]string{},
		toolDescs:         map[string]bgTool{},
		bgTools:           map[string]bgTool{},
		openPerms:         map[string]bool{},
		appDataDir:        s.AppDataDir,
		subMeta:           map[string]subLaunchMeta{},
		subToolArgs:       map[string]map[string]any{},
		subagents:         map[string]*acpSubagent{},
		subByConv:         map[string]*acpSubagent{},
		seenConvIDs:       map[string]bool{},
		reattachMode:      reattached,
		subPollInterval:   subPoll,
		subCh:             make(chan struct{}, 1),
		settleDelay:       settleDelay,
		reattachActive:    reattached && s.ReattachRunning && !s.ReattachUnsolicited,
		unsolicitedActive: reattached && s.ReattachRunning && s.ReattachUnsolicited,
		qCh:               make(chan struct{}, 1),
		steers:            s.Steers,
		answers:           make(chan promptAnswer, 16),
		readDone:          make(chan struct{}),
		workerDone:        make(chan struct{}),
		out:               make(chan cli.Batch, 256),
		done:              make(chan struct{}),
	}
	if reattached {
		// Avoid colliding with any in-flight pre-restart JSON-RPC request IDs.
		c.seq.Store(1_000_000)
		c.restoreReattachedSubagents(s.ReattachTasks)
	}
	go c.promptWorker()
	go c.read()
	return c
}

func (c *acpSession) Events() <-chan cli.Batch { return c.out }
func (c *acpSession) Done() <-chan struct{}    { return c.done }
func (c *acpSession) Err() error               { return c.err }

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

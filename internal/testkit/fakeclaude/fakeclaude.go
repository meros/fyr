// Package fakeclaude is a scripted stand-in for the `claude` CLI that speaks the
// same stream-json control protocol. Test binaries run it when the
// environment has FYR_FAKE_CLAUDE=1, so tests drive the real client code
// against a real child process.
//
// The first word of each user message picks the behaviour:
//
//	ask      asks one AskUserQuestion and reports the answer
//	approve  asks for Bash permission and reports allow or deny
//	fail     ends the run with an API error
//	hang     waits until interrupted
//	pr       runs `gh pr create` and prints a PR URL
//	crash    exits with code 3 during the run
//	agentbg [F] starts a background agent, ends its turn, and reports the
//	         agent's progress. When a gate path F is given, the agent
//	         completes once F exists (or stops if stdin closes first);
//	         without F it stays running until stdin closes.
//	agentwork starts a background agent and ends its turn; the agent then
//	         writes its own assistant messages (parent_tool_use_id set)
//	         every 50 ms until an interrupt, which kills it with the CLI's
//	         task_updated killed, task_notification stopped and an empty
//	         background_tasks_changed, before the interrupt's control
//	         response, as claude does
//	bg       ends its turn, then starts a second turn on its own (as the CLI
//	         does when a background task finishes) with no user message
//	bgwait N|F starts a background task, ends its turn, and N ms later,
//	         or once the gate path F exists (so a test ends the task
//	         itself, whatever the load), starts a turn on its own whose Bash call asks the PreToolUse
//	         hook; when stdin is closed by then, the call is refused with
//	         the CLI's reject text and no request, as claude
//	         2.1.322 does. The fake, like the CLI, waits for its background
//	         tasks before it exits on a closed stdin.
//	deaf N starts a background task of N ms, ends its turn, and from
//	         then on reads nothing more from stdin (no message, no control
//	         request), as claude 2.1.322 after its input closed; when the
//	         task ends it starts one turn by itself and exits
//	refused makes one Bash call that the CLI refuses with its reject
//	         text, without asking Fyr
//	sub      runs one subagent (Task tool) before it answers
//	merge U  calls mcp__fyr__change_request {change: U, ask: merge}
//	         over HTTP from --mcp-config and reports the tool's text
//	gate     asks the PreToolUse hook about "gh pr merge 1" and reports it
//	heavy    makes one Bash call "make test", asks the PreToolUse hook and
//	         replies "hook: <decision>|<reason>|<additionalContext>|timeout=<the
//	         gate matcher's timeout from initialize>"
//	mcpstatus reports whether the MCP server answered at startup, as the
//	         real CLI connects its MCP servers before the first turn
//	tool N   runs a tool for N ms, asks the PostToolUse hook and replies
//	         "context: <its additionalContext>"
//	subtool  runs a subagent (Agent tool) that makes one tool call, then
//	         ends the Agent tool; it asks the PostToolUse hook after each, as
//	         the CLI does (the subagent's input names agent_id and
//	         agent_type), and replies "sub: <context> top: <context>"
//	long N runs a foreground Bash call ("sleep") for N ms; a control
//	         request background_tasks for its tool_use_id moves it to the
//	         background as claude 2.1.327 does: the call returns at once
//	         with the CLI's text, the queued messages are taken in, and the
//	         command ends N ms after it started with a task_notification; "long N queued" ends the
//	         foreground command only once N ms have passed and a message
//	         waits in the queue, so a test that sends one orders its steps
//	         without racing the clock
//	slow N runs a tool for N ms, then takes in every queued message at
//	         that tool boundary and replies "took in: <texts>"
//	hold     runs a tool until a message "release" is queued, then takes
//	         in every queued message and replies "took in: <texts>"
//	stall    hold with a WebFetch call instead of Bash: a tool that hangs
//	view H   publishes a live view with headline H over MCP during the turn
//	launch   replies "launch: base=… token=set-<last 2>|unset effort=… model=…"
//	recall   replies "recall: <first user message of the session transcript>"
//	saymerge writes "merge" at the start of its text and calls nothing
//	other    replies "echo: <text>"
//
// With -p (a system job's print run) the fake reads the prompt from stdin
// and prints one result message: "echo: <prompt's first line>". FYR_FAKE_PRINT_FAIL=1 makes the print run fail.
//
// When initialize registers a Stop hook (callback "view"), every turn that
// ends without an error asks it, as the CLI does: a block reply writes the
// synthetic user message and the stop-hook-error notification, then runs a
// forced turn that publishes a view with headline "after stop hook", and
// asks again with stop_hook_active true.
//
// With CLAUDE_CONFIG_DIR set, the fake keeps a session transcript as the CLI
// does, in <dir>/projects/<cwd with every non-alphanumeric as ->/<session>.jsonl
// plus a <session>/tool-results/ folder, and --resume of a session without a
// transcript there exits at once with "No conversation found".
// FYR_FAKE_NORESUME=1 makes every --resume fail that way.
//
// FYR_FAKE_OLD_CLI=1 plays a CLI before 2.1.327: its init names no
// capabilities and it answers background_tasks with an error.
//
// FYR_FAKE_INIT_DELAY_FILE names a file whose number is how many ms the
// fake waits before it answers initialize. While the file says "hold" the fake
// does not answer; it goes on when a number replaces the word, or when the
// file is gone (the test ended).
//
// As the real CLI does, a user message with a uuid waits in a queue and is
// reported as command_lifecycle queued, started (taken in), completed (its
// turn ended) or cancelled (control request cancel_async_message).
package fakeclaude

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type msg = map[string]any

// fake is one run of the fake CLI: its arguments, the session it plays and
// the state its verbs share.
type fake struct {
	args []string
	out  io.Writer

	wmu       sync.Mutex
	pmu       sync.Mutex
	pending   map[string]chan msg
	interrupt chan struct{}
	// gateTimeout: the timeout initialize gave the PreToolUse matcher.
	gateTimeout atomic.Value
	session     string
	mcpURL      string
	mcpAuth     string
	mcpAtStart  string
	model       string

	stopHook bool
	postHook bool
	stops    int

	// closed: stdin closed; eof is closed with it; bgwg: background tasks
	// the exit waits for.
	closed atomic.Bool
	// bgAgent is the running background agent of agentwork, killed by
	// the next interrupt.
	bgAgent atomic.Bool
	// deaf: the fake reads nothing more.
	deaf atomic.Bool
	eof  chan struct{}
	bgwg sync.WaitGroup

	qmu   sync.Mutex
	queue []queued
	qsig  chan struct{}

	// fg is the running foreground call of long, which background_tasks
	// moves.
	fgmu   sync.Mutex
	fgID   string
	fgMove chan struct{}
}

type queued struct{ uuid, text string }

func newFake(args []string, out io.Writer) *fake {
	return &fake{
		args:       args,
		out:        out,
		pending:    map[string]chan msg{},
		interrupt:  make(chan struct{}, 1),
		session:    "fake-session",
		mcpAtStart: "none",
		model:      "fake-model",
		eof:        make(chan struct{}),
		qsig:       make(chan struct{}, 1),
	}
}

// Main runs the fake CLI on the process's arguments, stdin and stdout.
func Main() {
	f := newFake(os.Args, os.Stdout)
	if slices.Contains(f.args, "-p") {
		f.printMain(os.Stdin)
		return
	}
	f.main(os.Stdin)
}

// arg is the value after flag name, or "".
func (f *fake) arg(name string) string {
	v := ""
	for i, a := range f.args {
		if a == name && i+1 < len(f.args) {
			v = f.args[i+1]
		}
	}
	return v
}

// capabilities is what the init names: the move of a foreground Bash
// call, unless the fake plays an older CLI.
func capabilities() []any {
	if os.Getenv("FYR_FAKE_OLD_CLI") == "1" {
		return nil
	}
	return []any{"background_tasks_moves_bash_v1"}
}

func (f *fake) main(stdin io.Reader) {
	resume := false
	for i, a := range f.args {
		if (a == "--session-id" || a == "--resume") && i+1 < len(f.args) {
			f.session = f.args[i+1]
			resume = a == "--resume"
		}
		if a == "--mcp-config" && i+1 < len(f.args) {
			var cfg struct {
				MCPServers map[string]struct {
					URL     string            `json:"url"`
					Headers map[string]string `json:"headers"`
				} `json:"mcpServers"`
			}
			// Fyr passes a file; a JSON string still works.
			raw := []byte(f.args[i+1])
			if !strings.HasPrefix(strings.TrimSpace(f.args[i+1]), "{") {
				raw, _ = os.ReadFile(f.args[i+1])
			}
			json.Unmarshal(raw, &cfg)
			f.mcpURL, f.mcpAuth = cfg.MCPServers["fyr"].URL, cfg.MCPServers["fyr"].Headers["Authorization"]
		}
		if a == "--model" && i+1 < len(f.args) {
			f.model = f.args[i+1]
		}
	}
	if resume {
		if _, err := os.Stat(f.transcript()); os.Getenv("FYR_FAKE_NORESUME") == "1" || (os.Getenv("CLAUDE_CONFIG_DIR") != "" && err != nil) {
			fmt.Fprintln(os.Stderr, "No conversation found with session ID: "+f.session)
			f.write(msg{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": f.session})
			os.Exit(1)
		}
	}
	if f.mcpURL != "" {
		// The real CLI connects MCP servers while it starts, before initialize.
		if out := f.callMCPList(); out == "" {
			f.mcpAtStart = "ok"
		} else {
			f.mcpAtStart = out
		}
	}
	go func() {
		for {
			q, ok := f.takeOne()
			if !ok {
				<-f.qsig
				continue
			}
			took := f.turn(q.text)
			f.lifecycle(q.uuid, "completed")
			for _, t := range took {
				f.lifecycle(t.uuid, "completed")
			}
		}
	}()
	sc := bufio.NewScanner(stdin)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m msg
		if f.deaf.Load() || json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch m["type"] {
		case "control_request":
			f.controlRequest(m)
		case "control_response":
			r, _ := m["response"].(msg)
			id, _ := r["request_id"].(string)
			f.pmu.Lock()
			ch := f.pending[id]
			delete(f.pending, id)
			f.pmu.Unlock()
			if ch != nil {
				inner, _ := r["response"].(msg)
				ch <- inner
			}
		case "user":
			mm, _ := m["message"].(msg)
			text := ""
			if cs, ok := mm["content"].([]any); ok {
				var parts []string
				images := 0
				for _, c := range cs {
					if b, _ := c.(msg); b["type"] == "text" {
						t, _ := b["text"].(string)
						parts = append(parts, t)
					} else if b["type"] == "image" {
						images++
					}
				}
				text = strings.Join(parts, "\n")
				for i := 0; i < images; i++ {
					text += " [image]"
				}
			}
			uuid, _ := m["uuid"].(string)
			f.enqueue(queued{uuid: uuid, text: text})
		}
	}
	// The CLI keeps running for its background tasks after stdin closes.
	f.closed.Store(true)
	close(f.eof)
	f.bgwg.Wait()
}

// controlRequest answers one control request from Fyr.
func (f *fake) controlRequest(m msg) {
	req, _ := m["request"].(msg)
	id, _ := m["request_id"].(string)
	if req["subtype"] == "interrupt" {
		select {
		case f.interrupt <- struct{}{}:
		default:
		}
		if f.bgAgent.Swap(false) {
			f.write(msg{"type": "system", "subtype": "task_updated", "task_id": "ag2", "patch": msg{"status": "killed"}})
			f.write(msg{"type": "system", "subtype": "task_notification", "task_id": "ag2", "tool_use_id": "tu_ag2", "status": "stopped", "summary": "Audit sources"})
			f.write(msg{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{}})
		}
	}
	resp := msg{}
	if req["subtype"] == "background_tasks" {
		// As claude 2.1.327: the answer first, then the tool call
		// sees the move and returns.
		if os.Getenv("FYR_FAKE_OLD_CLI") == "1" {
			f.write(msg{"type": "control_response", "response": msg{"subtype": "error", "request_id": id,
				"error": "Unsupported control request subtype: background_tasks"}})
			return
		}
		use, _ := req["tool_use_id"].(string)
		f.fgmu.Lock()
		moved := use != "" && use == f.fgID
		move := f.fgMove
		if moved {
			f.fgID = ""
		}
		f.fgmu.Unlock()
		f.write(msg{"type": "control_response", "response": msg{"subtype": "success", "request_id": id, "response": msg{"backgrounded": moved}}})
		if moved {
			close(move)
		}
		return
	}
	if req["subtype"] == "cancel_async_message" {
		uuid, _ := req["message_uuid"].(string)
		resp = msg{"cancelled": f.cancelQueued(uuid)}
	}
	if req["subtype"] == "initialize" {
		// a start slowed by a thrashing host; the file holds
		// the delay in ms, read at each start.
		if file := os.Getenv("FYR_FAKE_INIT_DELAY_FILE"); file != "" {
			var ms int
			for {
				b, err := os.ReadFile(file)
				if err != nil {
					break
				}
				// An empty file is one the test is writing right now.
				if _, err := fmt.Sscan(string(b), &ms); err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		hooks, _ := req["hooks"].(msg)
		_, f.stopHook = hooks["Stop"]
		_, f.postHook = hooks["PostToolUse"]
		if pre, _ := hooks["PreToolUse"].([]any); len(pre) > 0 {
			m0, _ := pre[0].(msg)
			f.gateTimeout.Store(fmt.Sprint(m0["timeout"]))
		}
		// a built-in, a terminal-only one and a skill, in the
		// CLI's shape.
		resp = msg{"commands": []any{
			msg{"name": "compact", "description": "Clear the conversation but keep a summary", "argumentHint": "<optional custom summarization instructions>"},
			msg{"name": "clear", "description": "Clear the conversation", "argumentHint": ""},
			msg{"name": "fake-skill", "description": "A skill of the test folder", "argumentHint": "<topic>"},
		}, "models": []any{msg{"value": "fake-model"}}}
	}
	f.write(msg{"type": "control_response", "response": msg{"subtype": "success", "request_id": id, "response": resp}})
}

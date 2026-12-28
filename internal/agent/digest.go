package agent

import (
	"github.com/meros/fyr/internal/cli"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/toolname"
)

type toolInfo struct {
	name  string
	input map[string]any
}

// digest turns stream messages into row facts. It keeps the tool uses of
// the session so a tool_result can be matched to its call, and tracks open
// top-level tools so Activity moves to "Thinking" once they finish.
type digest struct {
	tools     map[string]toolInfo
	openTools map[string]bool
	// openBash are the Bash calls still running, a subagent's too
	// (a long command is progress).
	openBash map[string]bool
	// adopted is a top-level call that was open when a fyrd restart adopted
	// the process: its id is gone with the old
	// digest, so it counts as open until a top-level result Fyr cannot
	// match, or the model speaking again, shows it ended.
	adopted bool
}

func newDigest() *digest {
	return &digest{tools: map[string]toolInfo{}, openTools: map[string]bool{}, openBash: map[string]bool{}}
}

func (d *digest) resetOpen() {
	d.openTools = map[string]bool{}
	d.openBash = map[string]bool{}
	d.adopted = false
}

// open is the count of open top-level tool calls.
func (d *digest) open() int {
	n := len(d.openTools)
	if d.adopted {
		n++
	}
	return n
}

// digestOut is what one message changes. Empty fields change nothing.
type digestOut struct {
	Activity string
	// ActivityKind is Activity's code.
	ActivityKind string
	Summary      string
	Subagents    int // added
	PRURL        string
	PRURLs       []string
	// IssueURLs are the issues gh issue create printed.
	IssueURLs []string
	// OpenBash is the count of running Bash calls when this message
	// changed it, else nil.
	OpenBash *int
}

func (d *digest) feed(m cli.Message) digestOut {
	var o digestOut
	top := !m.FromSubagent()
	closedAny := false
	sawThinking := false
	if top && m.Role == cli.Assistant && d.adopted {
		// The model answers only once its open call returned.
		d.adopted = false
		closedAny = true
	}
	for _, b := range m.Blocks {
		switch b := b.(type) {
		case cli.ToolCall:
			d.tools[b.ID] = toolInfo{b.Name, b.Input}
			if b.Name == "Bash" && b.ID != "" {
				d.openBash[b.ID] = true
				o.OpenBash = d.bashCount()
			}
			if !top {
				continue
			}
			if b.ID != "" {
				d.openTools[b.ID] = true
			}
			if a := activityLabel(b.Name, b.Input); a != "" {
				o.Activity = a
				o.ActivityKind = activityKind(b.Name)
			}
			if b.Name == "Task" || b.Name == "Agent" {
				o.Subagents++
			}
		case cli.Thinking:
			if m.Role == cli.Assistant && top {
				sawThinking = true
			}
		case cli.Text:
			if m.Role == cli.Assistant && top {
				if s := firstLine(b.Text); s != "" {
					o.Summary = s
				}
			}
		case cli.ToolResult:
			id := b.ToolUseID
			if d.openBash[id] {
				delete(d.openBash, id)
				o.OpenBash = d.bashCount()
			}
			if top && id != "" {
				if d.openTools[id] {
					delete(d.openTools, id)
					closedAny = true
				} else if d.adopted {
					d.adopted = false
					closedAny = true
				}
			}
			ti := d.tools[id]
			cmd, _ := ti.input["command"].(string)
			if ti.name == "Bash" && strings.Contains(cmd, "gh issue create") {
				for _, u := range createdIssues(b.Text) {
					if !containsStr(o.IssueURLs, u) {
						o.IssueURLs = append(o.IssueURLs, u)
					}
				}
			}
			if ti.name == "Bash" && strings.Contains(cmd, "gh pr create") {
				for _, u := range createdPRs(b.Text) {
					o.PRURL = u
					if !containsStr(o.PRURLs, u) {
						o.PRURLs = append(o.PRURLs, u)
					}
				}
			}
		}
	}
	if top && o.Activity == "" && d.open() == 0 && (closedAny || sawThinking) {
		o.Activity = "Thinking"
		o.ActivityKind = core.ActThinking
	}
	return o
}

func (d *digest) bashCount() *int {
	n := len(d.openBash)
	return &n
}

// createdPRs are the unique PR URLs gh pr create printed on their own lines,
// in order. A URL inside other text (a test run that mentions the command) is
// not a created PR.
func createdPRs(out string) []string {
	var urls []string
	for _, line := range strings.Split(out, "\n") {
		if u, ok := core.CanonicalPR(strings.TrimSpace(line)); ok && !containsStr(urls, u) {
			urls = append(urls, u)
		}
	}
	return urls
}

// createdIssues are the unique issue URLs gh issue create printed on their
// own lines, in order.
func createdIssues(out string) []string {
	var urls []string
	for _, line := range strings.Split(out, "\n") {
		if u, ok := core.CanonicalIssue(strings.TrimSpace(line)); ok && !containsStr(urls, u) {
			urls = append(urls, u)
		}
	}
	return urls
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return core.TruncHead(l, 160)
		}
	}
	return ""
}

// taskFrom reads one task event of the CLI. event is
// "started" or "ended" when the timeline should record it, else "".
func taskFrom(e cli.TaskChanged) (k core.Task, event string, ok bool) {
	t := e.Task
	k.ID = t.ID
	if k.ID == "" {
		return k, "", false
	}
	switch e.Phase {
	case cli.TaskStarted:
		k.Description, k.Type, k.Status = taskWords(t.Type, t.Description), t.Type, core.TaskRunning
		k.Background = t.Background
		k.ToolUseID = t.ToolUseID
		return k, "started", true
	case cli.TaskProgress:
		k.Activity = core.TruncHead(firstLine(t.Description), 120)
		if k.Activity == "" {
			k.Activity = t.LastTool
		}
		if t.ToolUses >= 0 {
			k.ToolUses = t.ToolUses
		}
		if t.Tokens >= 0 {
			k.Tokens = t.Tokens
		}
		return k, "", true
	case cli.TaskUpdated:
		k.Status = taskStatus(t.Status)
		if k.Status == "" || k.Status == core.TaskRunning {
			return k, "", k.Status != ""
		}
		return k, "ended", true
	case cli.TaskEnded:
		k.Status, k.Summary = taskStatus(t.Status), core.TruncHead(firstLine(t.Summary), 200)
		if k.Status == "" {
			k.Status = core.TaskCompleted
		}
		return k, "ended", true
	}
	return k, "", false
}

// taskWords is the CLI's description of a task as the owner reads it: the CLI
// gives the command itself when the agent described none.
func taskWords(typ, desc string) string {
	if desc == "" {
		return ""
	}
	return core.TaskWords(core.Task{Type: typ, Description: desc})
}

// taskStatus maps the CLI's status words to Fyr's: the CLI says killed
// for a task its interrupt or TaskStop ended,
// which is stopped, never finished.
func taskStatus(s string) core.TaskStatus {
	if s == "killed" {
		return core.TaskStopped
	}
	return core.TaskStatus(s)
}

// taskTool names the tool that started a task: the CLI reports a
// Monitor as a local_bash, and only its tool call tells them apart.
func (d *digest) taskTool(toolUseID string) string {
	return d.tools[toolUseID].name
}

// taskCommand is the command of the Bash that started a task, or "".
func (d *digest) taskCommand(toolUseID string) string {
	cmd, _ := d.tools[toolUseID].input["command"].(string)
	return cmd
}

// taskList is the tasks that run now.
func taskList(e cli.BackgroundTasks) []core.Task {
	var out []core.Task
	for _, t := range e.Tasks {
		out = append(out, core.Task{ID: t.ID, Description: taskWords(t.Type, t.Description), Type: t.Type, Status: core.TaskRunning, Background: true})
	}
	return out
}

// fyrDoing says what a call to one of Fyr's own tools is, as the owner reads
// it: they know the act, not the tool's name.
var fyrDoing = map[string]string{
	toolname.Ask:           "Asking you a question",
	toolname.ChangeList:    "Reading the changes",
	toolname.ChangeOpen:    "Opening a change",
	toolname.ChangeRequest: "Asking for a merge",
	toolname.ChangeUpdate:  "Updating a change",
	toolname.FyrState:      "Reading the thread's state",
	toolname.Goal:          "Working on the goal's list",
	toolname.Workspace:     "Reading the workspace",
	toolname.HostSetup:     "Setting up the host",
	toolname.IssueLink:     "Linking an issue",
	toolname.KeepProcess:   "Keeping a process running",
	toolname.OfferAction:   "Offering a next step",
	toolname.PRCreate:      "Opening a PR",
	toolname.ProjectLearn:  "Updating the playbook",
	toolname.ProjectSetup:  "Setting up the project",
	toolname.RunRequest:    "Asking you to run a command",
	toolname.SettleRequest: "Asking to settle",
	toolname.ThreadHold:    "Changing what is on hold",
	toolname.ThreadNew:     "Starting a thread",
	toolname.ThreadRead:    "Reading another thread",
	toolname.ThreadRename:  "Renaming the thread",
	toolname.ThreadSend:    "Writing to another thread",
	toolname.Threads:       "Looking at the threads",
	toolname.ViewPublish:   "Updating the view",
	toolname.ViewState:     "Reading the view",
	toolname.ViewUnchanged: "Checking the view",
	toolname.Watch:         "Setting a wait",
}

// activityLabel is the live, human-readable line for a tool call: the agent's own description when there is one, else a short
// present-tense sentence. Bookkeeping calls return "" and leave the line.
func activityLabel(name string, in map[string]any) string {
	str := func(k string) string { s, _ := in[k].(string); return strings.TrimSpace(s) }
	if d := str("description"); d != "" && (name == "Bash" || name == "Task" || name == "Agent") {
		return core.TruncHead(firstLine(d), 80)
	}
	base := func(p string) string {
		if i := strings.LastIndex(p, "/"); i >= 0 {
			return p[i+1:]
		}
		return p
	}
	switch name {
	case "ToolSearch", "TodoWrite", "ListMcpResourcesTool", "ReadMcpResourceTool":
		return ""
	case "Bash":
		return core.CommandWords(str("command"))
	case "Read":
		return "Reading " + base(str("file_path"))
	case "Edit", "MultiEdit", "NotebookEdit":
		return "Editing " + base(str("file_path"))
	case "Write":
		return "Writing " + base(str("file_path"))
	case "Grep":
		return "Searching for " + core.TruncHead(str("pattern"), 60)
	case "Glob":
		return "Listing " + core.TruncHead(str("pattern"), 60)
	case "WebSearch":
		return "Searching the web for " + core.TruncHead(str("query"), 60)
	case "WebFetch":
		u := str("url")
		if i := strings.Index(u, "://"); i >= 0 {
			u = u[i+3:]
		}
		if i := strings.Index(u, "/"); i >= 0 {
			u = u[:i]
		}
		return "Reading " + u
	case "Task", "Agent":
		return core.TruncHead(firstLine(str("prompt")), 80)
	}
	if strings.HasPrefix(name, "mcp__") {
		parts := strings.SplitN(strings.TrimPrefix(name, "mcp__"), "__", 2)
		if len(parts) == 2 {
			if parts[0] == "fyr" && parts[1] == "show" {
				if t := str("title"); t != "" {
					return "Showing " + core.TruncHead(t, 60)
				}
				return "Showing a preview"
			}
			if parts[0] == "fyr" && fyrDoing[parts[1]] != "" {
				return fyrDoing[parts[1]]
			}
			server := parts[0]
			switch server {
			case "github":
				server = "GitHub"
			default:
				if server != "" {
					server = strings.ToUpper(server[:1]) + server[1:]
				}
			}
			return server + " " + strings.ReplaceAll(parts[1], "_", " ")
		}
	}
	return name
}

// activityKind is the code of a top-level tool call's activity: the clients draw one icon per code.
// toolActivity says whether an ActivityKind names an open tool call, not
// thinking or a start.
func toolActivity(kind string) bool {
	switch kind {
	case core.ActCommand, core.ActEdit, core.ActRead, core.ActSearch, core.ActWeb, core.ActAgent, core.ActTool, core.ActApproval:
		return true
	}
	return false
}

func activityKind(name string) string {
	switch name {
	case "Bash", "BashOutput", "KillShell":
		return core.ActCommand
	case "Edit", "MultiEdit", "NotebookEdit", "Write":
		return core.ActEdit
	case "Read":
		return core.ActRead
	case "Grep", "Glob":
		return core.ActSearch
	case "WebSearch", "WebFetch":
		return core.ActWeb
	case "Task", "Agent":
		return core.ActAgent
	}
	return core.ActTool
}

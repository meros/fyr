// Package toolname names Fyr's agent MCP tools, for the code that declares
// them (internal/engine/tools) and the texts and code that name them: the
// prompts, the notices and the fake CLI. An agent sees a tool of server fyr
// as Prefix + its name.
package toolname

// Prefix is what an agent's CLI puts before a tool of Fyr's MCP server.
const Prefix = "mcp__fyr__"

const (
	Ask           = "ask"
	ChangeList    = "change_list"
	ChangeOpen    = "change_open"
	ChangeRequest = "change_request"
	ChangeUpdate  = "change_update"
	FyrState      = "fyr_state"
	Goal          = "goal"
	HostSetup     = "host_setup"
	IssueLink     = "issue_link"
	KeepProcess   = "keep_process"
	OfferAction   = "offer_action"
	PRCreate      = "pr_create"
	ProjectLearn  = "project_learn"
	ProjectSetup  = "project_setup"
	RunRequest    = "run_request"
	SettleRequest = "settle_request"
	Show          = "show"
	ThreadHold    = "thread_hold"
	ThreadNew     = "thread_new"
	ThreadRead    = "thread_read"
	ThreadRename  = "thread_rename"
	ThreadSend    = "thread_send"
	Threads       = "threads"
	ViewPublish   = "view_publish"
	ViewState     = "view_state"
	ViewUnchanged = "view_unchanged"
	Watch         = "watch"
	Workspace     = "workspace"
	WorkspaceTry  = "workspace_try"
)

// All is every tool name, as the server lists them (sorted).
var All = []string{Ask, ChangeList, ChangeOpen, ChangeRequest, ChangeUpdate, FyrState, HostSetup, IssueLink, KeepProcess, OfferAction, PRCreate, ProjectLearn, ProjectSetup, RunRequest, SettleRequest, Show, ThreadHold, ThreadNew, ThreadRead, ThreadRename, ThreadSend, Threads, ViewPublish, ViewState, ViewUnchanged, Watch, Workspace, WorkspaceTry}

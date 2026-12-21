// Package core holds Fyr's pure domain logic: the thread model, the
// attention function and the Action registry. Nothing in this package does
// I/O, so every rule here is covered by table tests.
package core

import (
	"strings"
	"time"
)

// Owner is the only user in v1. The data model keeps the user dimension
// (R19) so several users per host need no migration later.
const Owner = "owner"

// Thread is one conversation with one agent session in one directory. Its
// parts are components (#33): the Conversation (the agent's run state), the
// Live view, the Settle and the Actions. The project's name is not stored:
// clients get it from ProjectID.
type Thread struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// TitleBy is who named the thread last: the owner's name is kept
	// against the agent's (V0.69); "" for a title from the first message.
	TitleBy string `json:"titleBy,omitempty"`
	// TitleAuto is where the thread is in its automatic titles
	// (V0.auto-title): TitleAutoFirst, TitleAutoStart, TitleAutoDone; ""
	// for a thread named at its start or made before them.
	TitleAuto string `json:"titleAuto,omitempty"`
	// LastAsker is the person's actor behind the newest message to the
	// agent ("device:<id>", "local:owner"); "" when Fyr or another agent
	// wrote it (V0.project-icons-on-demand).
	LastAsker string `json:"lastAsker,omitempty"`
	Cwd       string `json:"cwd"`
	ProjectID string `json:"projectId,omitempty"` // V0.23
	// ProjectManual: the thread was filed by hand; folder matching never
	// moves it again (V0.55).
	ProjectManual bool      `json:"projectManual,omitempty"`
	Owner         string    `json:"owner"`
	Visibility    string    `json:"visibility"`
	Profile       string    `json:"profile"`
	Model         string    `json:"model"`
	Effort        string    `json:"effort,omitempty"` // V0.50: "" is the provider's default
	SessionID     string    `json:"sessionId"`
	Branch        string    `json:"branch,omitempty"` // read with git after each run
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`

	// Conversation is the agent's run state. Its fields stay at the top
	// level of the stored and the wire JSON.
	Conversation
	// ActivityAt moves when something happens that the user should look at:
	// a run ends, a question opens, a failure, a PR change.
	ActivityAt time.Time  `json:"activityAt"`
	Decisions  []Decision `json:"decisions,omitempty"`
	// HeldAsks are the agent's merge asks that wait for CI on their head
	// (V0.136): recorded, not asked. Fyr opens one as a Decision when the
	// merge can run, and closes it when CI fails or GitHub cannot merge.
	HeldAsks []Decision `json:"heldAsks,omitempty"`
	// QuietMerge is the change whose auto-approved merge is the thread's
	// latest news (V0.200): no push for it. A new ask or message clears it.
	QuietMerge string `json:"quietMerge,omitempty"`
	// NotYet are the PR heads (pr URL → head) the owner said Not yet to
	// merging (V0.quiet-void-notyet (2)): the agent's merge ask on one is
	// refused until the owner's next message or a new head.
	NotYet map[string]string `json:"notYet,omitempty"`
	// SplitNudged: Fyr told the agent once to start its other topics in
	// threads of their own (V0.thread-focus).
	SplitNudged bool `json:"splitNudged,omitempty"`
	// NoGoalOffer: the owner said No to making this thread a goal
	// (V0.goals-record); it is not offered again.
	NoGoalOffer bool `json:"noGoalOffer,omitempty"`
	// Changes are the thread's change records (V0.59, decision 0018). A PR
	// lives on its code change (#32).
	Changes []Change `json:"changes,omitempty"`
	// Issues are the GitHub issues the thread links (V0.thread-issues).
	Issues []Issue `json:"issues,omitempty"`
	// Refs are the host change records the thread shows (#35): observed
	// branches, one record per repo and branch on the host.
	Refs []Ref `json:"refs,omitempty"`
	// MainChange is the id of the code change whose PR the PR tab shows and
	// the PR commands act on (#32); "" when the thread has no main PR.
	MainChange string `json:"mainChange,omitempty"`
	// Actions are the thread's own actions and their last runs (V0.60, #31).
	// A change and the live view hold their own.
	Actions
	// Live is the live view: whether the agent keeps one, its page, state,
	// upkeep times and actions (V0.37).
	Live *LiveView `json:"live,omitempty"`
	// Settle is when the thread settled (#33); what settles it are Rules.
	Settle Settle `json:"settle,omitzero"`
	// SettleAsk is the agent's word that its work is done
	// (V0.settle-request), on a project that asks the owner: the thread shows
	// a Settle chip. A new run, a message and a settle clear it.
	SettleAsk *SettleAsk `json:"settleAsk,omitempty"`
	// PinnedAt is when the owner pinned the thread (V0.104): it sorts above
	// every other thread. Snooze, settle and archive drop it; only the
	// owner pins.
	PinnedAt *time.Time `json:"pinnedAt,omitempty"`
	// Rules are the thread's armed watches (SPEC 7, #46): settle conditions,
	// the deploy watch, the built-in actions and the agent's own.
	Rules []Rule `json:"rules,omitempty"`
	// Feed is the agent's queue of notices not delivered yet (#47).
	Feed Feed `json:"feed,omitzero"`
	// Kept are other threads' agents' messages that wait while a card for
	// the owner is open here (V0.kept-sends).
	Kept       []KeptMsg  `json:"kept,omitempty"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
	// ShelvedAt is when the thread was put away with its archived project
	// (V0.project-archive): the fronts leave it out of the inbox until a new
	// message or question brings it back, which clears it (returnShelved).
	ShelvedAt *time.Time `json:"shelvedAt,omitempty"`

	Parent string `json:"parent,omitempty"` // the thread whose agent started it (V0.22)
	// HandedOverFrom and HandedOverTo link threads across a trans-host
	// handover (decision 0039, V0.trans-host-handover).
	HandedOverFrom *HandoverLink `json:"handedOverFrom,omitempty"`
	HandedOverTo   *HandoverLink `json:"handedOverTo,omitempty"`

	// GoalActs are what Fyr did here under a goal's rules, newest last
	// (V0.goal-rules).
	GoalActs []GoalAct `json:"goalActs,omitempty"`

	// slim marks a cold thread's row (SlimThread, V0.cold-threads-engine):
	// never stored, never reduced. JSON drops it.
	slim bool
}

// HandoverLink points to the counterpart thread on another host after a
// cross-host handover (decision 0039, V0.trans-host-handover).
type HandoverLink struct {
	HostID   string `json:"hostId"`
	HostName string `json:"hostName,omitempty"`
	ThreadID string `json:"threadId"`
}

// Conversation is the run state of the thread's agent session (SPEC 3.3),
// written only by observations from the agent.
type Conversation struct {
	Running bool `json:"running"`
	// RunUnsolicited is true while the active run was opened by the CLI on its
	// own (a reactive wakeup without a session/prompt RPC), so reattaching
	// across a fyrd restart knows whether the turn expects a JSON-RPC
	// stopReason response or must settle on silence (V0.agy-reattach-settle).
	RunUnsolicited bool `json:"runUnsolicited,omitempty"`
	// Starting is set while Fyr starts the agent for a message the owner or
	// another thread sent and the run has not begun yet
	// (V0.starting-moves): a fresh process can take a minute to start.
	Starting     *time.Time `json:"starting,omitempty"`
	RunStartedAt *time.Time `json:"runStartedAt,omitempty"`
	Activity     string     `json:"activity,omitempty"` // last tool or text, one line
	// ActivityKind is what Activity does, as a code the clients draw an icon
	// for (V0.state-glyphs): thinking, command, edit, read, search, web,
	// agent, tool, approval or starting; empty when no run goes.
	ActivityKind string `json:"activityKind,omitempty"`
	Subagents    int    `json:"subagents,omitempty"`
	Summary      string `json:"summary,omitempty"` // last assistant text, one line
	Tasks        []Task `json:"tasks,omitempty"`   // subagents and background tasks (V0.16)
	// Plan is the agent's own list of steps as it last reported it
	// (V0.agent-plan): claude's to-do list, an ACP agent's plan. Settling
	// the thread clears it.
	Plan    []PlanStep `json:"plan,omitempty"`
	Failure *Failure   `json:"failure,omitempty"`
	// GoalRestarted: a goal's rule restarted the thread and nobody moved it
	// since. MessageLostAt is when a message last died unread with its
	// process (V0.goal-rules).
	GoalRestarted bool       `json:"goalRestarted,omitempty"`
	MessageLostAt *time.Time `json:"messageLostAt,omitempty"`
	// QuotaResumes counts consecutive automatic continues after a provider
	// quota stop (V0.quota-auto-continue): bounded so a provider that keeps
	// rejecting with quota stops for the owner instead of looping.
	QuotaResumes   int        `json:"quotaResumes,omitempty"`
	QuotaResumedAt *time.Time `json:"quotaResumedAt,omitempty"`
	// QuotaOut is the thread's account out of quota until a time, as any
	// thread on it found (V0.quota-account-out); Held are the owner's
	// messages kept for that time instead of starting a run it refuses.
	QuotaOut *QuotaOut `json:"quotaOut,omitempty"`
	Held     []HeldMsg `json:"held,omitempty"`
	// FallbackVisited records source account keys already left by automatic
	// mid-thread quota fallback (decision 0046 §5) so a thread cannot
	// ping-pong back to an account it already left. Cleared only on non-quota
	// RunEnded, revive(), owner thread.handover, and thread.dismiss /
	// thread.settle (never in resetAutoResumes or KindHandoverDone).
	FallbackVisited []string `json:"fallbackVisited,omitempty"`
	// OverloadRetries counts consecutive automatic retries after a passing
	// provider failure (V0.overload-retry); it picks the next wait of the
	// schedule and bounds it.
	OverloadRetries   int        `json:"overloadRetries,omitempty"`
	OverloadRetriedAt *time.Time `json:"overloadRetriedAt,omitempty"`
	// RunEnds counts the runs that ended: runEnded Rules compare with it.
	RunEnds int `json:"runEnds,omitempty"`
	// RunEndedAt is when the last run ended (V0.101): a failure is the
	// owner's StopAfter later (need.go).
	RunEndedAt *time.Time `json:"runEndedAt,omitempty"`
	// Stopped: at the last reduce no run or task was in progress and the
	// last run ended StopAfter ago or more (V0.101). The clock re-reduces at
	// RunEndedAt + StopAfter (NextCheck), so it turns on with no new effect.
	Stopped bool `json:"stopped,omitempty"`
	// Outbox holds the messages the agent has not read yet (V0.33).
	Outbox []OutMsg `json:"outbox,omitempty"`
	// Conduct is how the thread's session takes the owner's actions
	// (decision 0048), as its CLI last said.
	Conduct Conduct `json:"conduct,omitzero"`
	// Unresponsive is set while the live agent process does not take what
	// Fyr writes to it (V0.143): a message, a Stop. Any output clears it.
	Unresponsive *Unresponsive `json:"unresponsive,omitempty"`
	// MachineWait is set while Fyr holds off starting or judging the agent
	// because the host thrashes (V0.153): it waits instead of killing.
	MachineWait *MachineWait `json:"machineWait,omitempty"`
	// GateHold is set while the gate holds the thread's heavy command back
	// because memory is short (V0.gate-hold-visible): the command did not run
	// and the thread is told when it may. It is not in the pool's queue, so
	// this record is what shows the thread as waiting.
	GateHold *GateHold `json:"gateHold,omitempty"`
	// Frozen is set while the memory guard has some of the thread's work
	// frozen (V0.freeze-visible): its processes sit still and the row must
	// not read them as running.
	Frozen *Frozen `json:"frozen,omitempty"`
	// Handover is set while the thread moves to another profile (V0.45).
	Handover *Handover `json:"handover,omitempty"`
	// SlotQueued: the thread has a place in the host's queue for heavy jobs
	// (V0.185). The pool owns the queue; this copy is what Conditions read.
	SlotQueued bool `json:"slotQueued,omitempty"`
	// ProgressAt is the live run's last progress, NoProgress its silence
	// past NoProgressAfter, OpenBash its Bash calls still running
	// (V0.no-progress).
	ProgressAt *time.Time  `json:"progressAt,omitempty"`
	NoProgress *NoProgress `json:"noProgress,omitempty"`
	OpenBash   int         `json:"openBash,omitempty"`
}

// ViewOn reports that the agent keeps a live view (V0.37).
func (t *Thread) ViewOn() bool { return t.Live != nil && t.Live.Enabled }

// PlanStep is one step of the agent's plan (V0.agent-plan). Status is
// pending, active or done.
type PlanStep struct {
	Text   string     `json:"text"`
	Status StepStatus `json:"status"`
}

// Handover is a move to another profile that is going on (SPEC 0.5 V0.45).
type Handover struct {
	To    string `json:"to"`
	Model string `json:"model,omitempty"`
	// Effort is the effort picked for the target (V0.model-choice); nil keeps the thread's.
	Effort *string   `json:"effort,omitempty"`
	At     time.Time `json:"at"`
	// Auto is true when Fyr started this handover via automatic quota fallback (decision 0046 §5).
	Auto bool `json:"auto,omitempty"`
}

// OutMsg is a message sent to the agent and not read yet (SPEC 0.5 V0.33).
// State is "sent" (written, no report from the agent), "queued" (in the
// agent's queue, it can be taken back) or "accepted" (the agent has it and
// reads it at its next step; decision 0048).
type OutMsg struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Text is what Fyr wrote to the CLI (V0.143): a restart delivers it
	// again to the next process.
	Text string `json:"text,omitempty"`
	// Attachments are ids of stored files attached to this unread message (decision 0046 §5).
	Attachments []string `json:"attachments,omitempty"`
	// Pending: the message is in the conversation but Fyr has not yet
	// handed it to a process (its start was still under way); Text is then
	// the sender's words and From their thread. A Fyr restart delivers it
	// again instead of losing it (V0.first-message-restart).
	Pending bool   `json:"pending,omitempty"`
	From    string `json:"from,omitempty"`
}

// Conduct is how a thread's session takes the owner's actions (decision
// 0048): the same press on every CLI, with what it does on this one.
type Conduct struct {
	// Reads is when a message sent during a turn reaches the agent: "step"
	// (at its next step, in the same turn) or "turn" (once the turn ended);
	// "" before a session said.
	Reads string `json:"reads,omitempty"`
}

// MachineWait: since when and why Fyr waits for the machine (V0.153).
type MachineWait struct {
	Since time.Time `json:"since"`
	Why   string    `json:"why"`
}

// GateHold: since when and why the gate holds a heavy command back.
type GateHold struct {
	Since time.Time `json:"since"`
	Why   string    `json:"why"`
}

// Frozen: since when and why the memory guard holds the thread's work
// frozen. Keys names each freeze ("job": the slotted job, "work":
// undeclared heavy work); the record ends when the last one does.
type Frozen struct {
	Since time.Time `json:"since"`
	Why   string    `json:"why"`
	Keys  []string  `json:"keys"`
}

// Unresponsive says since when the agent process has said nothing and why
// Fyr holds it unresponsive (V0.143).
type Unresponsive struct {
	Since  time.Time `json:"since"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// View is the per-user state of one entity (R19): the read watermark and the
// user's Rules (a snooze, SPEC 7.1 viewer).
type View struct {
	User   string    `json:"user"`
	Entity string    `json:"entity"`
	SeenAt time.Time `json:"seenAt"`
	Rules  []Rule    `json:"rules,omitempty"`
	// ChangesLook is the owner's last look at the Changes tab and the
	// Viewed marks (V0.65). Not sent in the thread DTO.
	ChangesLook *ChangesLook `json:"changesLook,omitempty"`
}

// ChangesLook is what the Changes tab showed: the head commit and each
// file's blob id, and the files marked Viewed with the blob they had then
// (SPEC 0.5 V0.65).
type ChangesLook struct {
	Head   string            `json:"head"`
	At     time.Time         `json:"at"`
	Files  map[string]string `json:"files,omitempty"`
	Viewed map[string]string `json:"viewed,omitempty"`
}

// FileViewed reports whether the file was marked Viewed with this content;
// the mark resets by itself when the content changes.
func FileViewed(v *View, path, blob string) bool {
	if v == nil || v.ChangesLook == nil {
		return false
	}
	b, ok := v.ChangesLook.Viewed[path]
	return ok && b == blob
}

// Task is a native subagent or background task of the thread's session
// (SPEC 0.5 V0.16), as the CLI reports it.
type Task struct {
	ID          string     `json:"id"`
	Description string     `json:"description,omitempty"`
	Type        string     `json:"type,omitempty"` // local_agent, local_bash, …
	Status      TaskStatus `json:"status,omitempty"`
	Activity    string     `json:"activity,omitempty"`
	Summary     string     `json:"summary,omitempty"`
	ToolUses    int        `json:"toolUses,omitempty"`
	Tokens      int        `json:"tokens,omitempty"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	// V0.195: Background is the CLI's is_backgrounded (it reports every
	// foreground Bash as a task too); Tool is the tool that started it
	// (a Monitor is a local_bash as well). QuietSince: the thread has used
	// almost no CPU since then while this task ran; QuietTold: the agent
	// was woken about it, which happens once per task.
	Background bool   `json:"background,omitempty"`
	Tool       string `json:"tool,omitempty"`
	// V0.subagent-timeline: the tool_use id of the Task/Agent call that
	// started it, so the agents strip opens that subagent's timeline.
	ToolUseID  string     `json:"toolUseId,omitempty"`
	QuietSince *time.Time `json:"quietSince,omitempty"`
	QuietTold  bool       `json:"quietTold,omitempty"`
	// V0.quiet-remote-wait, V0.quiet-nix-daemon: the command visibly waits on
	// a remote system or a separate-cgroup daemon (RemoteWait), so its quiet
	// is judged over QuietRemoteAfter.
	RemoteWait bool `json:"remoteWait,omitempty"`
	// V0.stall-on-row (2): ReportDue is when a subagent ended saying its
	// report comes later (the CLI's SubagentHandback); ReportLost: it did
	// not come within ReportLostAfter and the agent was told.
	ReportDue  *time.Time `json:"reportDue,omitempty"`
	ReportLost bool       `json:"reportLost,omitempty"`
	// V0.task-end-once: an ended timeline line was already written for this
	// run of the task; cleared if the same task starts again.
	EndLogged bool `json:"endLogged,omitempty"`
}

// RunningTasks counts the conversation's running tasks.
func (t *Conversation) RunningTasks() int {
	n := 0
	for _, k := range t.Tasks {
		if k.Status == TaskRunning {
			n++
		}
	}
	return n
}

// Failure is the reason the last run did not finish normally.
type Failure struct {
	Class   string    `json:"class"` // api, auth, mcp, process, restart, error
	Message string    `json:"message"`
	At      time.Time `json:"at"`
	// HostStop: Fyr ended the run as it stopped, and a goal's rule restarts
	// it at the next start (V0.goal-rules).
	HostStop bool `json:"hostStop,omitempty"`
}

// Decision is a question or an approval that waits for the user.
type Decision struct {
	ID        string       `json:"id"`
	Kind      DecisionKind `json:"kind"`
	Assignee  string       `json:"assignee"`
	Questions []Question   `json:"questions,omitempty"`
	Tool      string       `json:"tool,omitempty"`
	Input     any          `json:"input,omitempty"`
	Agent     string       `json:"agent,omitempty"` // which subagent asked, when known
	// JudgeNote is the approval judge's short reason when it escalated a
	// tool call to the owner (V0.tool-approval-judge).
	JudgeNote string `json:"judgeNote,omitempty"`
	// Shape is the command shape of an approval the judge escalated
	// (V0.approval-rule-suggest): the owner's answer counts for it.
	Shape  *RuleShape `json:"shape,omitempty"`
	Effect *EffectReq `json:"effect,omitempty"`
	// Async: the agent asked with Fyr's ask tool (V0.ask-tool) and is not
	// waiting in a tool call: the question does not need the process, and
	// the answer reaches the agent as a notice.
	Async     bool      `json:"async,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// EffectReq is an effect the agent asked Fyr to run (SPEC 5.10, V0.12).
type EffectReq struct {
	// ID is the effect that runs it, set by the runner; a result reported
	// later (a deploy) names it.
	ID     string         `json:"id,omitempty"`
	Action string         `json:"action"`
	Args   map[string]any `json:"args"`
	Reason string         `json:"reason,omitempty"`
	// Ask is the decision whose yes runs this effect (V0.merge-pending-held):
	// a merge the runner refuses only for pending CI puts that ask back.
	Ask string `json:"ask,omitempty"`
	// V0.merge-brief: on a merge ask, what the agent says of it and what
	// Fyr read of the PR when it was asked.
	Brief *MergeBrief `json:"brief,omitempty"`
	Facts *MergeFacts `json:"facts,omitempty"`
}

type Question struct {
	Question    string   `json:"question"`
	Header      string   `json:"header,omitempty"`
	Options     []Option `json:"options"`
	MultiSelect bool     `json:"multiSelect,omitempty"`
}

type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// Recommended marks the option the agent suggests (V0.one-decision): the
	// card shows it with a small "suggested" mark.
	Recommended bool `json:"recommended,omitempty"`
}

// PR is a pull request snapshot as GitHub reported it. It lives on its code
// change (Change.PR, #32).
type PR struct {
	URL      string  `json:"url"`
	Repo     string  `json:"repo"`
	Number   int     `json:"number"`
	Title    string  `json:"title,omitempty"`
	State    PRState `json:"state"`
	Checks   Checks  `json:"checks"`
	Review   string  `json:"review,omitempty"`
	Conflict bool    `json:"conflict,omitempty"`
	// V0.mergeable-unknown: GitHub had not computed mergeable yet (UNKNOWN,
	// while it recomputes after a push to the head or the base); Conflict
	// then says nothing, and the change keeps what the last known read said.
	MergeUnknown bool       `json:"mergeUnknown,omitempty"`
	Branch       string     `json:"branch,omitempty"` // the head branch (V0.59)
	CheckedAt    *time.Time `json:"checkedAt,omitempty"`
	// V0.66: the head and merge commits, and the failed checks' annotations
	// (carried to the change, not stored on the PR).
	Head        string       `json:"head,omitempty"`
	MergeSHA    string       `json:"mergeSha,omitempty"`
	MergedAt    *time.Time   `json:"mergedAt,omitempty"`
	Annotations []Annotation `json:"-"`
	// V0.97: what the Ready rule reads. MergeState is GitHub's
	// mergeStateStatus (CLEAN, HAS_HOOKS, BLOCKED, BEHIND, ...).
	Draft      bool   `json:"draft,omitempty"`
	MergeState string `json:"mergeState,omitempty"`
	AutoMerge  bool   `json:"autoMerge,omitempty"`
	// V0.98 (1): the base branch; Stacked when it is not the repo's
	// default branch, and InDefault, read after the merge, whether the
	// merge commit is in the default branch (nil: not known).
	Base      string `json:"base,omitempty"`
	Stacked   bool   `json:"stacked,omitempty"`
	InDefault *bool  `json:"inDefault,omitempty"`
	// V0.stacked-merge-ask: the number of another open PR Fyr tracks in the
	// same repo whose head branch is this PR's base (0: none). The host sets
	// it from its threads when the poller reports the PR.
	BaseOpen int `json:"baseOpen,omitempty"`
	// V0.136: how many of the head's checks finished, of how many GitHub
	// lists, and the names of the failed ones (the poller's read).
	ChecksDone   int      `json:"checksDone,omitempty"`
	ChecksTotal  int      `json:"checksTotal,omitempty"`
	FailedChecks []string `json:"failedChecks,omitempty"`
	// V0.136: when GitHub reads the PR as BLOCKED with its checks green,
	// the rule types active on its base (GitHub's rules API: pull_request,
	// required_signatures, ...), the required checks that did not report on
	// the head, and whether the base has classic branch protection.
	Rules         []string `json:"rules,omitempty"`
	MissingChecks []string `json:"missingChecks,omitempty"`
	Protected     bool     `json:"protected,omitempty"`
	// V0.review-threads: what the base's pull_request rules ask of the PR
	// (the most approvals any of them requires, and whether one requires
	// its review threads resolved), and how many of its review threads are
	// unresolved (read in the poll's batched query; -1: not read).
	Approvals         int  `json:"approvals,omitempty"`
	ThreadResolution  bool `json:"threadResolution,omitempty"`
	UnresolvedThreads int  `json:"unresolvedThreads,omitempty"`
	// V0.sensitive-pr: the PR has the GitHub label "sensitive".
	Sensitive bool `json:"sensitive,omitempty"`
	// V0.workflow-scope: the OAuth scope GitHub needs to merge this PR that
	// Fyr's gh login lacks ("workflow": the PR edits .github/workflows/),
	// or "". The poller reads the login's scopes once and the PR's files
	// only when a scope is missing.
	MissingScope string `json:"missingScope,omitempty"`
	// Closes are the issues GitHub says the PR closes, as the poll's
	// batched read saw them (V0.thread-issues). They move to the thread's
	// Issues and are not stored on the PR.
	Closes []Issue `json:"-"`
	// V0.fresh-ci: the default branch's tip and its commit time, as the
	// poll's batched read saw them (only on a PR whose base is that
	// branch); MainUnread when the read could not see main (gh pr view).
	// CIBase is the main a merge train's green local/test names, CIAt when
	// the oldest green pull_request run on the head was created (its merge
	// ref is main at that moment), and MergeParent the merge commit's first
	// parent: main just before this PR landed.
	Main        string     `json:"main,omitempty"`
	MainAt      *time.Time `json:"mainAt,omitempty"`
	MainUnread  bool       `json:"mainUnread,omitempty"`
	CIBase      string     `json:"ciBase,omitempty"`
	CIAt        *time.Time `json:"ciAt,omitempty"`
	MergeParent string     `json:"mergeParent,omitempty"`
}

// PRState is a pull request's state as GitHub names it (OPEN, MERGED,
// CLOSED), or PRMissing, which only Fyr sets (V0.pr-state-type).
type PRState string

// The states a PR can have. PRMissing is the state Fyr observes when GitHub
// answers that the PR or its repository does not exist (V0.72): the change
// ends as abandoned with MissingPRLabel, and nothing polls the URL again.
const (
	PROpen    PRState = "OPEN"
	PRMerged  PRState = "MERGED"
	PRClosed  PRState = "CLOSED"
	PRMissing PRState = "MISSING"
)

// MissingPRLabel is the label of a change whose PR is PRMissing.
const MissingPRLabel = "the PR does not exist on GitHub"

// Open reports whether the PR is open; false for a nil PR.
func (p *PR) Open() bool { return p != nil && p.State == PROpen }

// Merged reports whether the PR is merged; false for a nil PR.
func (p *PR) Merged() bool { return p != nil && p.State == PRMerged }

// Closed reports whether the PR was closed without a merge; false for a nil PR.
func (p *PR) Closed() bool { return p != nil && p.State == PRClosed }

// Main is the thread's main code change, the one with the PR the PR tab
// shows (#32), or nil.
func (t *Thread) Main() *Change {
	c := FindChange(t, t.MainChange)
	if c == nil || c.PR == nil || c.Dismissed {
		return nil
	}
	return c
}

// MainPR is the main change's PR snapshot, or nil.
func (t *Thread) MainPR() *PR {
	if c := t.Main(); c != nil {
		return c.PR
	}
	return nil
}

// PRChange resolves ref (a PR URL, owner/repo#N, #N, or change id/key) to a
// change of t that holds a PR. When ref is empty, it returns the main change
// or, if none is set, the newest non-dismissed PR change (open ones first).
func (t *Thread) PRChange(ref string) *Change {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		if c := t.Main(); c != nil {
			return c
		}
		return t.nextPRChange("")
	}
	if u, ok := CanonicalPR(ref); ok {
		ref = u
	}
	if c := FindChange(t, ref); c != nil && c.PR != nil {
		return c
	}
	return nil
}

// nextPRChange is the newest non-dismissed PR change on t other than skipID,
// preferring an open, in-flight PR over a merged or closed one.
func (t *Thread) nextPRChange(skipID string) *Change {
	var fallback *Change
	for i := len(t.Changes) - 1; i >= 0; i-- {
		c := &t.Changes[i]
		if c.ID == skipID || c.PR == nil || c.Dismissed {
			continue
		}
		if c.OpenPR() {
			return c
		}
		if fallback == nil {
			fallback = c
		}
	}
	return fallback
}

// Unread: a message in this delivery state is still in the outbox, not read
// by the agent (V0.33, decision 0048).
func Unread(state string) bool {
	return state == "sent" || state == "queued" || state == "accepted"
}

// SetOutbox records a message's delivery state: an unread one (sent,
// queued, accepted) keeps it in the outbox, any other state (read,
// cancelled, lost) removes it.
func SetOutbox(t *Thread, id, state string) {
	for i, m := range t.Outbox {
		if m.ID == id {
			if Unread(state) {
				t.Outbox[i].State = state
			} else {
				t.Outbox = append(t.Outbox[:i:i], t.Outbox[i+1:]...)
			}
			return
		}
	}
	if Unread(state) {
		t.Outbox = append(t.Outbox, OutMsg{ID: id, State: state})
	}
}

// SetOutboxPending marks an unread message as not yet handed to a process,
// or as handed (V0.first-message-restart).
func SetOutboxPending(t *Thread, id string, pending bool, from string) {
	for i := range t.Outbox {
		if t.Outbox[i].ID == id {
			t.Outbox[i].Pending, t.Outbox[i].From = pending, from
		}
	}
}

// SetOutboxText keeps the text of an unread message (V0.143).
func SetOutboxText(t *Thread, id, text string) {
	for i := range t.Outbox {
		if t.Outbox[i].ID == id {
			t.Outbox[i].Text = text
		}
	}
}

// SetOutboxAttachments keeps the attachment ids of an unread message (decision 0046 §5).
func SetOutboxAttachments(t *Thread, id string, atts []string) {
	if len(atts) == 0 {
		return
	}
	for i := range t.Outbox {
		if t.Outbox[i].ID == id {
			t.Outbox[i].Attachments = append([]string(nil), atts...)
		}
	}
}

// OutboxState is a message's state while it is unread, else "".
func OutboxState(t *Thread, id string) string {
	for _, m := range t.Outbox {
		if m.ID == id {
			return m.State
		}
	}
	return ""
}

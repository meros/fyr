// Package tools declares the agent MCP tools, each with
// mcp.Typed and its toolname, grouped by domain. A tool
// reads and acts on the engine only through Host: Apply, a few reads, and
// each domain's small interface declared beside its tools. The engine
// implements Host and registers the tools from Engine.Tools; this package
// never imports the engine. The change tools (change_open, change_update,
// change_request, pr_create) are declared in the engine itself.
package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// Host is what the tools of this package read and do on the engine.
type Host interface {
	// The domain work of the tools that need more than Apply and the reads
	// below, each declared beside its tools.
	holdHost         // thread_hold
	threadWorkHost   // thread_send, thread_rename, thread_new
	goalHost         // goal
	viewHost         // view_publish, view_state, view_unchanged
	showHost         // show
	projectSetupHost // project_setup
	projectLearnHost // project_learn
	hostSetupHost    // host_setup
	keepProcessHost  // keep_process

	// Apply takes an Input as the reducer does (the engine's Apply).
	Apply(in core.Input) (any, error)
	// Thread is a thread's record; Shown is it with the changes it shows
	// (its own and the host records it references), and those changes as
	// views in the same order (the engine's Shown).
	Thread(id string) (core.Thread, bool)
	Shown(id string) (core.Thread, []api.ChangeView, bool)
	// Snapshot is every thread as the inbox shows it.
	Snapshot() []api.Thread
	// SnapshotWhere is Snapshot of the threads keep takes; keep runs under
	// the engine's lock and only reads.
	SnapshotWhere(keep func(*core.Thread) bool) []api.Thread
	// Clock is the engine's now.
	Clock() time.Time
	// ReadMessages is the last messages of a thread as plain text for
	// thread_read, and whether older events were left unread.
	ReadMessages(id string, last int) (text string, more bool, err error)
	// RootPromptWhy is why a root request cannot ask for the owner's
	// password on this host, or "". Never called under the
	// engine's lock.
	RootPromptWhy() string
	// PinNote is the line that tells the agent its settle waits for the
	// owner's unpin, or "".
	PinNote(thread string) string
	// SettlesOnRequest reports that the thread's project settles on the
	// agent's request.
	SettlesOnRequest(thread string) bool
	// CheckDelivery checks a delivery Fyr can only check on the host (a
	// push, a file, a handoff) and returns the ref as Fyr names it and what
	// it found. Never called under the engine's lock.
	CheckDelivery(ctx context.Context, thread string, kind core.DeliveryKind, ref string) (string, string, error)
	// ResolveQuotaWhen fills every quota node of w from the host's quota
	// service, or refuses with the reason.
	ResolveQuotaWhen(ctx context.Context, thread string, w *core.When) error
	// ResolveDepWhen resolves every changeLanded node of w inside thread's
	// open workspace into canonical "<thread>/<change>", returning any
	// upstream landing facts already observed (squash-merge SHA ready).
	ResolveDepWhen(thread string, w *core.When) ([]core.DepLandedFact, error)
	// GiveBackQuiet ends the quiet turn thread got by its watch rule and says
	// whether the computer stayed calm; false when rule gave it none.
	GiveBackQuiet(thread, rule string) (string, bool)
	// CalmWaits is thread's place in the line for a calm host and why it
	// waits, "" when it does not.
	CalmWaits(thread string) string
}

// Register adds this package's tools to s.
func Register(s *mcp.Server, h Host) {
	for _, t := range []mcp.Tool{
		askTool(h),
		changeListTool(h),
		hostSetupTool(h),
		issueLinkTool(h),
		keepProcessTool(h),
		offerTool(h),
		projectLearnTool(h),
		projectSetupTool(h),
		runRequestTool(h),
		settleRequestTool(h),
		showTool(h),
		stateTool(h), // fyr_state, #47
		threadHoldTool(h),
		threadNewTool(h),
		threadReadTool(h),
		threadRenameTool(h),
		threadSendTool(h),
		threadsTool(h),
		viewPublishTool(h),
		viewStateTool(h),
		viewUnchangedTool(h),
		watchTool(h), // SPEC 7
		workspaceTool(h),
		workspaceTryTool(h),
	} {
		s.Add(t)
	}
	s.Alias(toolname.Goal, toolname.Workspace)
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// newID is an id with prefix, as the engine's NewID makes them.
func newID(prefix string) string {
	b := make([]byte, 8)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

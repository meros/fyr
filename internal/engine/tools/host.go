package tools

// Package tools holds the agent MCP tools of SPEC 0.5 V0.12 that need from
// the engine only its Apply, a few read queries and a few small methods
// (V0.engine-tools). The engine implements Host and registers them from
// Engine.Tools; this package never imports the engine, so the engine's own
// tests can use it.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
)

// Host is what the tools of this package read and do on the engine.
type Host interface {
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
	// the engine's lock and only reads (V0.settled-lock-cost).
	SnapshotWhere(keep func(*core.Thread) bool) []api.Thread
	// Clock is the engine's now.
	Clock() time.Time
	// ReadMessages is the last messages of a thread as plain text for
	// thread_read, and whether older events were left unread
	// (V0.thread-read-messages).
	ReadMessages(id string, last int) (text string, more bool, err error)
	// RootPromptWhy is why a root request cannot ask for the owner's
	// password on this host, or "" (V0.149 (4)). Never called under the
	// engine's lock.
	RootPromptWhy() string
	// PinNote is the line that tells the agent its settle waits for the
	// owner's unpin (V0.106), or "".
	PinNote(thread string) string
	// SettlesOnRequest reports that the thread's project settles on the
	// agent's request (V0.settle-request).
	SettlesOnRequest(thread string) bool
	// CheckDelivery checks a delivery Fyr can only check on the host (a
	// push, a file, a handoff) and returns the ref as Fyr names it and what
	// it found (V0.delivered). Never called under the engine's lock.
	CheckDelivery(ctx context.Context, thread string, kind core.DeliveryKind, ref string) (string, string, error)
	// ResolveQuotaWhen fills every quota node of w from the host's quota
	// service, or refuses with the reason (V0.quota-reset-wake).
	ResolveQuotaWhen(ctx context.Context, thread string, w *core.When) error
}

// Register adds this package's tools to s.
func Register(s *mcp.Server, h Host) {
	changeListTool(s, h)        // V0.59
	offerTool(s, h)             // V0.60
	runRequestTool(s, h)        // V0.149
	threadTools(s, h)           // V0.22
	s.Add(settleRequestTool(h)) // V0.settle-request
	s.Add(watchTool(h))
	s.Add(stateTool(h))
	s.Add(askTool(h)) // V0.ask-tool
}

// Obj builds an object schema. "required" is left out when empty: null is
// not valid JSON Schema, and the CLI drops every tool of a server when one
// schema is invalid.
func Obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// Str is a string property with its description.
func Str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

// SArg is the string argument k, trimmed, or "".
func SArg(a map[string]any, k string) string {
	v, _ := a[k].(string)
	return strings.TrimSpace(v)
}

// ListArg is the list of strings argument k; other items are left out.
func ListArg(a map[string]any, k string) []string {
	raw, _ := a[k].([]any)
	var out []string
	for _, x := range raw {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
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

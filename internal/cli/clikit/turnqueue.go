package clikit

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/meros/fyr/internal/cli"
)

// TurnQueue is an ordered queue of pending user messages for adapters that
// manage turn queueing on Fyr's side (agycli, picli). Callers synchronize
// access with their own session mutex so queue checks stay atomic with turn
// state.
type TurnQueue struct {
	items []cli.QueuedMessage
}

// Load replaces the queue with a copy of msgs (used when reattaching).
func (q *TurnQueue) Load(msgs []cli.QueuedMessage) {
	if len(msgs) == 0 {
		q.items = nil
		return
	}
	q.items = append([]cli.QueuedMessage(nil), msgs...)
}

// Len returns the number of queued messages.
func (q *TurnQueue) Len() int { return len(q.items) }

// Push appends msg to the back of the queue.
func (q *TurnQueue) Push(msg cli.QueuedMessage) {
	q.items = append(q.items, msg)
}

// PushFront prepends msg to the front of the queue (used when a steer is
// rejected because a run ended in flight).
func (q *TurnQueue) PushFront(msg cli.QueuedMessage) {
	q.items = append([]cli.QueuedMessage{msg}, q.items...)
}

// Pop removes and returns the front message, or false if empty.
func (q *TurnQueue) Pop() (cli.QueuedMessage, bool) {
	if len(q.items) == 0 {
		return cli.QueuedMessage{}, false
	}
	m := q.items[0]
	q.items = q.items[1:]
	return m, true
}

// Cancel removes the first queued message with the given ID, returning true if
// found.
func (q *TurnQueue) Cancel(id string) bool {
	for i, m := range q.items {
		if m.ID == id {
			q.items = append(q.items[:i], q.items[i+1:]...)
			return true
		}
	}
	return false
}

// Drain empties the queue and returns its previous items.
func (q *TurnQueue) Drain() []cli.QueuedMessage {
	items := q.items
	q.items = nil
	return items
}

// IsSlashCommand reports whether content starts with a "/command" text block,
// which adapters run as a turn of its own rather than steering an active turn.
func IsSlashCommand(content []cli.Msg) bool {
	for _, b := range content {
		if b["type"] == "text" {
			t, _ := b["text"].(string)
			return strings.HasPrefix(strings.TrimSpace(t), "/")
		}
	}
	return false
}

// MatchesToolPattern reports whether tool matches any entry in patterns (exact
// match, glob via path/filepath.Match, or trailing-wildcard prefix).
func MatchesToolPattern(tool string, patterns []string) bool {
	for _, pat := range patterns {
		if pat == tool {
			return true
		}
		if ok, _ := path.Match(pat, tool); ok {
			return true
		}
		if ok, _ := filepath.Match(pat, tool); ok {
			return true
		}
		if strings.HasSuffix(pat, "*") && strings.HasPrefix(tool, strings.TrimSuffix(pat, "*")) {
			return true
		}
	}
	return false
}

// ReadOnlyTools are canonical Fyr tool names that only inspect state.
var ReadOnlyTools = map[string]bool{
	"Read":                        true,
	"Grep":                        true,
	"Glob":                        true,
	"LS":                          true,
	"list_mcp_resources":          true,
	"list_mcp_resource_templates": true,
	"read_mcp_resource":           true,
	"tool_search":                 true,
}

// NeedsPermission reports whether a tool call requires owner approval under
// Fyr's permission mode when the CLI does not enforce modes itself.
func NeedsPermission(mode, tool string, allowed []string) bool {
	if MatchesToolPattern(tool, allowed) {
		return false
	}
	if ReadOnlyTools[tool] {
		return false
	}
	switch strings.TrimSpace(mode) {
	case "default", "plan":
		return true
	case "acceptEdits":
		return tool != "Edit" && tool != "Write"
	}
	return false
}

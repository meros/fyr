package agent

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
)

// V0.session-gone: the CLI deletes a session's transcript after the owner's
// cleanupPeriodDays, and --resume of it exits during initialize with "No
// conversation found with session ID". Fyr took that for machine pressure
// and tried again forever. Waiting mends nothing: the thread starts a fresh
// session that reads the conversation Fyr writes from its own log (the
// handover's rung 2, V0.45), and says so.

// noConversation is the CLI's words for a session it does not have.
const noConversation = "No conversation found"

// sessionGone says whether a failed start of the thread's own session
// failed because the CLI no longer has that session: the CLI said so, or
// it failed some other way not about resources and Fyr finds no transcript.
func (m *Manager) sessionGone(threadID string, err error) bool {
	t, ok := m.host.Thread(threadID)
	if !ok || t.SessionID == "" || err == nil {
		return false
	}
	if strings.Contains(err.Error(), noConversation) {
		return true
	}
	if resourceErr(err) {
		return false
	}
	_, rerr := m.resumable(t, m.cfg.Profile(t.Profile))
	return rerr != nil
}

// startFresh starts the thread on a new session with the conversation so
// far in a file, and records that the old session was gone.
func (m *Manager) startFresh(ctx context.Context, threadID string, cause error) (*session, error) {
	t, ok := m.host.Thread(threadID)
	if !ok {
		return nil, fmt.Errorf("no thread %s", threadID)
	}
	pr := m.cfg.Profile(t.Profile)
	o := &as{profile: pr, model: t.Model, session: newUUID(),
		effort: cli.EffortFor(pr.ModelCaps, t.Model, t.Effort, pr.DefaultEffort)}
	path := ""
	if c, ok := m.host.(Conversations); ok {
		conv, err := c.Conversation(threadID)
		if err == nil && strings.TrimSpace(conv) != "" {
			path, err = m.writeHandoverFile(threadID, "conversation", conv)
		}
		if err != nil {
			log.Printf("thread %s: the session is gone and the conversation could not be written: %v", threadID, err)
			path = ""
		}
	}
	if path != "" {
		o.addDirs = []string{filepath.Dir(path)}
	}
	log.Printf("thread %s: session %s is gone (%s); starting a fresh session", threadID, t.SessionID, core.TruncHead(firstLine(cause.Error()), 300))
	s, err := m.start(ctx, threadID, o)
	if err != nil {
		return nil, fmt.Errorf("the agent's session is gone (%s) and a fresh one did not start: %w", core.TruncHead(firstLine(cause.Error()), 200), err)
	}
	m.observe(threadID, core.KindSessionGone, core.SessionGoneArgs{Old: t.SessionID, New: o.session, Path: path,
		Note: core.TruncHead(firstLine(cause.Error()), 300)})
	return s, nil
}

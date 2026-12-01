package agent

import (
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/claudecli"
	"github.com/meros/fyr/internal/runner"
)

// Decision 0045 (2): the agent answers typed callbacks. These helpers drive
// them as Claude Code does, through claudecli's encoding, so the tests below
// keep the hook and permission JSON a claude process sees.

// hook answers a Claude Code hook callback of s's process.
func (m *Manager) hook(s *session, id string, in cli.Msg) cli.Msg {
	return claudecli.Hook(m.handlers(s), id, in)
}

// canUseTool answers a Claude Code can_use_tool request of s's process.
func (m *Manager) canUseTool(s *session, req cli.Msg) cli.Msg {
	return claudecli.Permission(m.handlers(s), req)
}

// initHooks is the hook config a claude process registers.
func initHooks(feed bool) cli.Msg {
	h := claudecli.HookConfig(checkpoints(feed))
	if h == nil {
		return cli.Msg{}
	}
	return h
}

// handle feeds s one stream-json message of a claude process, as its
// session's Events would.
func (m *Manager) handle(s *session, msg cli.Msg) {
	seq, _ := msg[runner.SeqKey].(int64)
	for _, e := range claudecli.Translate(msg) {
		m.on(s, e, seq)
	}
}

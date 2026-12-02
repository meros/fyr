package agent

import (
	"log"
	"sync"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
)

// V0.freeze-all: the owner freezes all work on this host. The processes are
// frozen by the host's job control (internal/cgroup); here no message or
// notice reaches an agent and no process starts until the thaw, and the
// watchdogs restart no frozen CLI for its silence. A message sent meanwhile
// is in the conversation at once and goes to the agent at the thaw, in the
// order it was sent; the thread says it waits for the owner's freeze.

// FreezeWhy is the thread's wait line while the owner's freeze holds.
const FreezeWhy = "all work is frozen on this host"

type heldSend struct {
	e      core.Effect
	result chan cli.TurnEnded
	trig   string
}

type freezeState struct {
	mu      sync.Mutex
	on      bool
	thawed  time.Time             // the last thaw: the watchdogs give the CLIs one AckTimeout
	sends   map[string][]heldSend // thread → what waits, oldest first
	feeds   map[string]bool       // threads whose notices wait
	order   []string              // threads in the order their first held item came
	waiting map[string]bool       // threads told they wait (MachineWait)
}

// Freeze holds every message and notice to the agents until Thaw.
func (m *Manager) Freeze() {
	m.fz.mu.Lock()
	m.fz.on = true
	m.fz.mu.Unlock()
}

// Frozen reports the owner's freeze.
func (m *Manager) Frozen() bool {
	m.fz.mu.Lock()
	defer m.fz.mu.Unlock()
	return m.fz.on
}

// Thaw ends the freeze: the watchdogs start counting again from now, and
// what waited goes to the agents, per thread in the order it was sent.
func (m *Manager) Thaw() {
	m.fz.mu.Lock()
	if !m.fz.on {
		m.fz.mu.Unlock()
		return
	}
	m.fz.on = false
	m.fz.thawed = time.Now()
	sends, feeds, order, waiting := m.fz.sends, m.fz.feeds, m.fz.order, m.fz.waiting
	m.fz.sends, m.fz.feeds, m.fz.order, m.fz.waiting = nil, nil, nil, nil
	m.fz.mu.Unlock()
	// A CLI that was frozen mid-turn said nothing meanwhile: its silence
	// counts from the thaw.
	now := time.Now()
	m.mu.Lock()
	for _, s := range m.sessions {
		s.lastOut = now
		for id, st := range s.out {
			if st == "sent" {
				s.sentAt[id] = now
			}
		}
	}
	m.mu.Unlock()
	if n := len(order); n > 0 {
		log.Printf("freeze-all: thawed; delivering what waited for %d threads", n)
	}
	for _, thread := range order {
		thread, ss, feed := thread, sends[thread], feeds[thread]
		if waiting[thread] {
			m.observe(thread, core.KindMachineWait, core.MachineWaitArgs{})
		}
		go func() {
			for _, h := range ss {
				if err := m.deliver(thread, h.e, h.result, h.trig); err != nil {
					log.Printf("thread %s: a message held by the freeze: %v", thread, err)
				}
			}
			if feed {
				if err := m.feed(thread); err != nil {
					log.Printf("thread %s: notices held by the freeze: %v", thread, err)
				}
			}
		}()
	}
}

// holding says the watchdogs must not count now: the freeze holds, or it
// ended less than one AckTimeout ago and the thawed CLIs catch up.
func (m *Manager) holding() bool {
	m.fz.mu.Lock()
	defer m.fz.mu.Unlock()
	return m.fz.on || (!m.fz.thawed.IsZero() && time.Since(m.fz.thawed) < m.cfg.AckTimeout)
}

// holdSend keeps a message for the thaw; false when no freeze holds.
func (m *Manager) holdSend(thread string, h heldSend) bool {
	m.fz.mu.Lock()
	if !m.fz.on {
		m.fz.mu.Unlock()
		return false
	}
	if m.fz.sends == nil {
		m.fz.sends = map[string][]heldSend{}
	}
	m.note(thread)
	m.fz.sends[thread] = append(m.fz.sends[thread], h)
	tell := m.tell(thread)
	m.fz.mu.Unlock()
	if tell {
		m.observe(thread, core.KindMachineWait, core.MachineWaitArgs{Why: FreezeWhy})
	}
	return true
}

// holdFeed keeps a thread's notices pending for the thaw; false when no
// freeze holds. The notices stay in the thread's queue meanwhile.
func (m *Manager) holdFeed(thread string) bool {
	m.fz.mu.Lock()
	defer m.fz.mu.Unlock()
	if !m.fz.on {
		return false
	}
	if m.fz.feeds == nil {
		m.fz.feeds = map[string]bool{}
	}
	m.note(thread)
	m.fz.feeds[thread] = true
	return true
}

// note keeps the order of the threads. Holds fz.mu.
func (m *Manager) note(thread string) {
	if len(m.fz.sends[thread]) == 0 && !m.fz.feeds[thread] {
		m.fz.order = append(m.fz.order, thread)
	}
}

// tell says whether thread is to be told it waits, once. Holds fz.mu.
func (m *Manager) tell(thread string) bool {
	if m.fz.waiting == nil {
		m.fz.waiting = map[string]bool{}
	}
	if m.fz.waiting[thread] {
		return false
	}
	m.fz.waiting[thread] = true
	return true
}

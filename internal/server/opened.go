package server

import (
	"log"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
)

// openGap: a device that sent no beat for a thread this long and shows it
// again opens it anew. A visible page beats every 20 s (web presence.ts), so
// this is several missed beats: a sleep, a closed lid, a lost link.
const openGap = 2 * time.Minute

// opens is what each device shows, so a beat that only says "still here"
// writes nothing (V0.round-measure).
type opens struct {
	mu   sync.Mutex
	last map[string]shown // by device
}

type shown struct {
	thread string
	beat   time.Time
}

// beat takes one focus beat: on, the device shows thread; !on, it left it.
// It reports whether the beat starts a visit: the first for that thread on
// that device, after a beat for another thread, after an off, or after
// openGap without a beat.
func (o *opens) beat(device, thread string, on bool, now time.Time) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.last == nil {
		o.last = map[string]shown{}
	}
	was, had := o.last[device]
	if !on {
		if had && was.thread == thread {
			delete(o.last, device)
		}
		return false
	}
	o.last[device] = shown{thread: thread, beat: now}
	return !had || was.thread != thread || now.Sub(was.beat) >= openGap
}

// threadShown writes one thread.opened event (core/opened.go) on the first
// beat of a device's visit to a thread; the beats after it write nothing.
func (s *Server) threadShown(device, thread string, on bool, actor, front string) {
	if device == "" || thread == "" || !s.opens.beat(device, thread, on, s.Engine.Now()) {
		return
	}
	in := core.Input{Source: core.FromOwner, Kind: core.KindThreadOpened, Thread: thread, Args: core.ThreadOpenedArgs{Device: device}, Actor: actor, Front: front}
	if _, err := s.Engine.Apply(in); err != nil {
		log.Printf("thread.opened %s: %v", thread, err)
	}
}

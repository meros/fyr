package main

import (
	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/front"
)

// hostBusy is GET /host/busy on the owner socket (V0.owner-host-busy): what
// runs on this host now, so a local script can restart fyrd when nothing does.
func (w *wiring) hostBusy() front.HostBusy {
	b := countBusy(w.mgr.Inspect(), w.jobs.LiveThreads())
	b.Deploy = w.dep != nil && w.dep.Busy()
	return b
}

// countBusy counts the threads in a turn (or starting one) and the threads
// with a background task or a held job, each thread once.
func countBusy(sessions map[string]agent.SessionState, jobs []string) front.HostBusy {
	var b front.HostBusy
	tasks := map[string]bool{}
	for th, s := range sessions {
		if s.TurnLive || s.Starting {
			b.Runs++
		}
		if s.BG > 0 {
			tasks[th] = true
		}
	}
	for _, th := range jobs {
		tasks[th] = true
	}
	b.Tasks = len(tasks)
	return b
}

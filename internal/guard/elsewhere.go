package guard

import "github.com/meros/fyr/internal/guard/resource"

// ElsewhereJob says a job's processes are clients whose heavy work runs
// outside the agents' slice: at least one process is a client, and every
// process that holds TurnMinRSS or more is one. A shell, a tail or a tee
// beside the client holds less and does not count; a compiler beside it does,
// and then the job's memory is its own (View.Elsewhere is false).
func ElsewhereJob(procs []resource.WorkUnit, client func(cmdline string) bool) bool {
	found := false
	for _, p := range procs {
		switch {
		case client(p.Command):
			found = true
		case p.RSS >= TurnMinRSS:
			return false
		}
	}
	return found
}

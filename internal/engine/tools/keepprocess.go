package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// keep_process (V0.176): the agent declares a process it started that must
// outlive its run (a dev server the owner asked for, a tunnel).

// keepProcessHost is what keep_process does on the engine.
type keepProcessHost interface {
	// KeepProcess keeps the process for d after the run of th ends; false
	// when this host does not end leftover processes.
	KeepProcess(th string, pid int, match string, d time.Duration, why string) (bool, error)
}

func keepProcessTool(h Host) mcp.Tool {
	type args struct {
		Pid   int      `json:"pid" desc:"The process's pid, or its parent's."`
		Match string   `json:"match" desc:"Text in its command line, e.g. \"vite --port 5173\" (at least 3 characters)."`
		Hours *float64 `json:"hours" desc:"How long to keep it, 1 to 24 (default 4)."`
		Why   string   `json:"why" desc:"What it is for, as the owner will read it."`
	}
	return mcp.Typed(toolname.KeepProcess, "Tell Fyr that a process you started must stay after your run ends (a dev server or a tunnel the owner asked for). Fyr ends a thread's leftover processes (anything in your thread that is not your CLI or its children: detached, orphaned or backgrounded and left) 30 min after your run ends, and all of them when the thread settles. A kept process stays until the keep expires; one started under `timeout` keeps its timeout without this. Name it by pid (from your pid file) or by a part of its command line.",
		func(_ context.Context, th string, a args) (string, error) {
			hours := 4.0
			if a.Hours != nil {
				hours = min(max(*a.Hours, 1), 24)
			}
			declared, err := h.KeepProcess(th, a.Pid, a.Match, time.Duration(hours*float64(time.Hour)), a.Why)
			if err != nil {
				return "", err
			}
			if !declared {
				return "This host does not end leftover processes; nothing to declare.", nil
			}
			return fmt.Sprintf("Kept for %g h, or until the thread settles. Stop it yourself when it is no longer needed.", hours), nil
		})
}

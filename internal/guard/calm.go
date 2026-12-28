package guard

import (
	"fmt"

	"github.com/meros/fyr/internal/guard/resource"
)

// A watch can wait for the host to be calm (V0.watch-host-idle): a thread
// that means to start work only on an idle computer arms {kind: "hostIdle",
// ms}, and Fyr wakes it after the host has been calm that long. Calm is read
// from the same signals admission reads, each where the host has it:
//
//   - no heavy job runs, is paused or waits in the queue: one that waits is
//     work already asked for, and goes first;
//   - under CalmBusy of the cores are busy (/proc/stat, without iowait; the
//     load average per core where there is none) and the CPU pressure is
//     under CalmPressure;
//   - a new job would not run slower (the slowdown probe under CalmSlowdown);
//   - the disk is not waited for (the host's io.pressure under CalmPressure);
//   - memory does not stall (neither the host's nor the agents' level above
//     ok), the agents' headroom is at least CalmHeadroom, and their swap is
//     not full.
//
// A host that has none of the CPU measures is never calm: a watch there
// would fire on nothing.
const (
	CalmBusy     = 0.25
	CalmPressure = 10.0
	CalmSlowdown = 1.3
	CalmHeadroom = 0.3
)

// HostCalm says the host is calm now, and when it is not, why in a few words.
func HostCalm(sig resource.Signals, s resource.Snapshot) (bool, string) {
	switch {
	case len(s.Held) > 0:
		return false, "a heavy job runs"
	case len(s.Waiting) > 0:
		return false, "a heavy job waits"
	case sig.HostBusy == nil && sig.Slowdown == nil:
		return false, "the CPU cannot be read"
	case sig.HostBusy != nil && *sig.HostBusy >= CalmBusy:
		return false, fmt.Sprintf("%.0f %% of the CPU is busy", *sig.HostBusy*100)
	case sig.CPUPressure != nil && *sig.CPUPressure >= CalmPressure:
		return false, fmt.Sprintf("CPU pressure %.0f %%", *sig.CPUPressure)
	case sig.Slowdown != nil && *sig.Slowdown >= CalmSlowdown:
		return false, fmt.Sprintf("new jobs run %.1f× slower", *sig.Slowdown)
	case sig.HostIO != nil && *sig.HostIO >= CalmPressure:
		return false, fmt.Sprintf("the disk is waited for %.0f %% of the time", *sig.HostIO)
	case sig.Stall == resource.StallElevated || sig.Stall == resource.StallCritical,
		sig.AgentsStall == resource.StallElevated || sig.AgentsStall == resource.StallCritical:
		return false, "memory stalls"
	case sig.Headroom != nil && *sig.Headroom < CalmHeadroom:
		return false, fmt.Sprintf("only %.0f %% of memory is free", *sig.Headroom*100)
	case sig.SwapFull:
		return false, "swap is full"
	}
	return true, ""
}

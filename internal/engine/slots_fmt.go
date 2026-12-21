package engine

import (
	"fmt"

	"github.com/meros/fyr/internal/guard/resource"
)

// hostName is how the heavy-job answers name this host (V0.163).
func (e *Engine) hostName() string {
	if e.HostName != "" {
		return e.HostName
	}
	return "this host"
}

// jobShare is a job's share of the host in words (V0.163): CPU and memory
// apart, or one share on a host that counts jobs.
func jobShare(s resource.Snapshot, owner string) string {
	for _, h := range append(s.Held, s.Waiting...) {
		if h.Owner == owner {
			if h.Need != nil {
				return fmt.Sprintf("≈ %.0f %% CPU, %.0f %% memory", h.CPUPct, h.MemPct)
			}
			return fmt.Sprintf("≈ %.0f %%", h.Pct)
		}
	}
	return "its share"
}

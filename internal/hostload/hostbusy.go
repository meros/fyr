package hostload

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/meros/fyr/internal/cgroup"
)

// cpuTimes is the host's first line of /proc/stat: the time all cores spent
// busy and in all (in clock ticks). Waiting for the disk (iowait) counts as
// neither busy nor idle here: it is left out of both, so a host that only
// waits for the disk does not read as calm through the CPU, and the disk's
// own pressure (HostIO) says how much it waits (V0.watch-host-idle).
type cpuTimes struct{ busy, total uint64 }

// readCPUTimes reads proc/stat's aggregate "cpu" line; false where there is
// none (macOS).
func readCPUTimes(proc string) (cpuTimes, bool) {
	b, err := os.ReadFile(filepath.Join(proc, "stat"))
	if err != nil {
		return cpuTimes{}, false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return cpuTimes{}, false
	}
	// user nice system idle iowait irq softirq steal (guest is in user).
	var v [8]uint64
	for i := 0; i < 8 && i+1 < len(f); i++ {
		v[i], _ = strconv.ParseUint(f[i+1], 10, 64)
	}
	busy := v[0] + v[1] + v[2] + v[5] + v[6] + v[7]
	return cpuTimes{busy: busy, total: busy + v[3]}, true
}

// busyShare is the share of the host's cores busy between two reads, 0 to 1;
// nil when the reads cannot be compared.
func busyShare(prev, cur cpuTimes) *float64 {
	if cur.total <= prev.total || cur.busy < prev.busy {
		return nil
	}
	s := float64(cur.busy-prev.busy) / float64(cur.total-prev.total)
	s = round2(clamp01(s))
	return &s
}

// hostBusy fills l.HostBusy and l.HostIO. With the reads of /proc/stat the
// share of busy cores since the last read; without them (macOS) the 1-minute
// load average per core, which lags but is what such a host has. Call it
// with s.mu held, after l.Load is read.
func (s *Sampler) hostBusy(l *Load, proc string, gapOK bool) {
	if t, ok := readCPUTimes(proc); ok {
		if gapOK && s.cpuSeen {
			l.HostBusy = busyShare(s.cpuPrev, t)
		}
		s.cpuPrev, s.cpuSeen = t, true
	} else if l.Cores > 0 && l.Load[0] > 0 {
		v := round2(clamp01(l.Load[0] / float64(l.Cores)))
		l.HostBusy = &v
	}
	if p, ok := cgroup.ReadPSI(filepath.Join(proc, "pressure", "io")); ok {
		v := p.Some
		l.HostIO = &v
	}
}

package hostload

import (
	"path/filepath"

	"github.com/meros/fyr/internal/cgroup"
)

// CPUPressureNow is CPU pressure some avg10 now: agents/cpu.pressure with a
// tree, else /proc/pressure/cpu; nil without PSI.
func (s *Sampler) CPUPressureNow() *float64 {
	proc := s.Proc
	if proc == "" {
		proc = "/proc"
	}
	path := filepath.Join(proc, "pressure", "cpu")
	if s.Tree != nil {
		path = filepath.Join(s.Tree.AgentsDir(), "cpu.pressure")
	}
	if p, ok := cgroup.ReadPSI(path); ok {
		v := p.Some
		return &v
	}
	return nil
}

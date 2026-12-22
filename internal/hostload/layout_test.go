// V0.agents-unit (decision 0036 (B), #221): with the module's agents slice
// each thread runs in a scope of its own outside fyrd's unit; without it, or
// without permission, the V0.80 layout stays. The cgroupfs is a plain
// directory and the probe is faked.
package hostload

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/meros/fyr/internal/cgroup"
)

func TestAgentsUnitLoadShowsTheLayoutAndReadsTheSlice(t *testing.T) {
	t.Parallel()
	o, _, _ := scopeFS(t, false)
	tr := cgroup.Setup(o)
	tr.Launch("t_a")
	sd := filepath.Join(o.FS, slice, "fyr-agent-t_a.scope")
	write(t, filepath.Join(sd, "memory.current"), "300")
	write(t, filepath.Join(o.FS, slice, "fyr-agent-t_a.1.scope", "memory.current"), "200")
	write(t, filepath.Join(o.FS, slice, "fyr-deploy-1-1.scope", "memory.current"), "50")
	write(t, filepath.Join(o.FS, slice, "memory.max"), "14G")
	proc := t.TempDir()
	write(t, filepath.Join(proc, "loadavg"), "0.1 0.2 0.3 1/2 3\n")
	write(t, filepath.Join(proc, "stat"), "cpu  1 2 3 4\n")
	l := (&Sampler{Tree: tr, Proc: proc, Cores: 4}).get()
	if l.CgroupLayout != cgroup.LayoutScope || l.Agents == nil || l.Agents.Memory != 1000 || l.Agents.MemoryMax != 14<<30 {
		t.Fatalf("load %+v agents %+v", l, l.Agents)
	}
	got := map[string]uint64{}
	for _, th := range l.Threads {
		got[th.ID] = th.Memory
	}
	if fmt.Sprint(got) != fmt.Sprint(map[string]uint64{"t_a": 500, cgroup.DeployDir: 50}) {
		t.Fatalf("threads %v", got)
	}
}

package hostload

import (
	"testing"

	"github.com/meros/fyr/internal/cgroup"
)

// Without /proc the Mac's sampler reads sysctl: a provider, a capacity of
// a share of the RAM, a headroom and a stall level, and the load average.
func TestDarwinSamplerReadsSysctl(t *testing.T) {
	t.Parallel()
	l := (&Sampler{Proc: t.TempDir(), Cores: 8}).Get()
	if l.Provider != "sysctl" || l.Capacity == nil || l.Capacity.CPU != 8 || l.Capacity.Memory == 0 {
		t.Fatalf("provider %q capacity %+v", l.Provider, l.Capacity)
	}
	if l.Headroom == nil || *l.Headroom <= 0 || *l.Headroom > 1 || l.MemoryStall == "" {
		t.Fatalf("headroom %v stall %q", l.Headroom, l.MemoryStall)
	}
	if l.Load[0] <= 0 && l.Load[1] <= 0 && l.Load[2] <= 0 {
		t.Fatalf("load %v", l.Load)
	}
	if !cgroup.CanBurst() {
		t.Fatal("no per-thread CPU clock")
	}
	if v, ok := cgroup.Burst(); !ok || v < 1 {
		t.Fatalf("burst %v %v", v, ok)
	}
}

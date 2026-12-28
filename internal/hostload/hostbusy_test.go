package hostload

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadCPUTimesLeavesIOWaitOut(t *testing.T) {
	dir := t.TempDir()
	// user nice system idle iowait irq softirq steal
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte("cpu  100 0 50 800 900 10 5 0 0 0\ncpu0 1 2 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, ok := readCPUTimes(dir)
	if !ok || c.busy != 165 || c.total != 965 {
		t.Fatalf("got %+v %v, want busy 165 total 965", c, ok)
	}
	b := busyShare(cpuTimes{busy: 100, total: 1000}, cpuTimes{busy: 150, total: 1100})
	if b == nil || *b != 0.5 {
		t.Fatalf("busyShare = %v, want 0.5", b)
	}
	if busyShare(c, c) != nil {
		t.Fatal("no time passed: want nil")
	}
	if _, ok := readCPUTimes(t.TempDir()); ok {
		t.Fatal("no stat file: want false")
	}
}

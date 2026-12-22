package cgroup

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// fakeProcTicks is one process of a fake /proc with its CPU ticks (user, 100 per second), its start and its PSS.
func fakeProcTicks(t *testing.T, proc string, pid, ticks, start int, pssKB int, argv ...string) {
	t.Helper()
	write(t, filepath.Join(proc, fmt.Sprint(pid), "cmdline"), strings.Join(argv, "\x00")+"\x00")
	write(t, filepath.Join(proc, fmt.Sprint(pid), "stat"), fmt.Sprintf("%d (x) S 1 0 0 0 0 0 0 0 0 0 %d 0 0 0 0 0 1 0 %d 0 0\n", pid, ticks, start))
	write(t, filepath.Join(proc, fmt.Sprint(pid), "smaps_rollup"), fmt.Sprintf("Rss: 999 kB\nPss:   %d kB\n", pssKB))
}
